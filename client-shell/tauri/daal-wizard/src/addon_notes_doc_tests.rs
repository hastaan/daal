//! Notes-only documents (specs/update-ladder-v2.md §6.1, §6.3, §6.7,
//! §6.8), driven through the real event (`freshness::run_event`), the
//! GitHub switch and the app-open pass. A recording helper stands in
//! for `sign-freshness` and `note-gittag`: it writes the document file
//! the way the real verb does and keeps every argument list, so the
//! tests read what the app asked for, in order.
//!
//! The vector tests read the shared directory lane 1A writes
//! (`publisher/deploy/freshness/testdata/notes-only-v1/`). They fail
//! when it is missing.

use std::path::PathBuf;
use std::sync::atomic::Ordering;
use std::sync::{Arc, Mutex};

use sha2::Digest;

use super::tests::{check_ok, connect_github, fx, noop, publish_ok, relay, Fx};
use super::*;
use crate::addons::NewAddon;
use crate::cli_bridge::{run_sign_freshness, BridgeError, SignFreshnessAnswer, SignFreshnessFail};

/// The fixture's clock (2027-01-15).
const NOW: i64 = 1_800_000_000;
/// An end date far past every clock these tests use.
const LIVE: &str = "2036-01-01T00:00:00Z";
const PACK_URL: &str = "https://packs.example.com/relay.sbp";

// ------------------------------------------------------------ the helper

/// What the recording helper answers `sign-freshness` with.
#[derive(Clone)]
enum Sign {
    Ok,
    /// Exit status and code, with the JSON on stdout.
    Fail(i32, &'static str),
    /// A helper built before the verb.
    TooOld,
}

struct Rec {
    /// Every argument list, in order.
    calls: Arc<Mutex<Vec<Vec<String>>>>,
    /// The container each `note-gittag publish` was handed (None: filler).
    containers: Arc<Mutex<Vec<Option<Value>>>>,
    /// How many publish-freshness calls had run when each signing ran.
    uploads_before_sign: Arc<Mutex<Vec<usize>>>,
    sign: Arc<Mutex<Sign>>,
}

impl Rec {
    fn signs(&self) -> Vec<Vec<String>> {
        self.calls
            .lock()
            .unwrap()
            .iter()
            .filter(|a| a.first().map(String::as_str) == Some("sign-freshness"))
            .cloned()
            .collect()
    }
    fn writes(&self) -> Vec<Option<Value>> {
        self.containers.lock().unwrap().clone()
    }
    fn set(&self, s: Sign) {
        *self.sign.lock().unwrap() = s;
    }
}

fn rfc(t: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp(t)
        .unwrap()
        .format(&time::format_description::well_known::Rfc3339)
        .unwrap()
}

fn flag<'a>(args: &'a [String], name: &str) -> Option<&'a str> {
    args.iter()
        .position(|a| a == name)
        .and_then(|i| args.get(i + 1))
        .map(String::as_str)
}

fn flags<'a>(args: &'a [String], name: &str) -> Vec<&'a str> {
    args.windows(2)
        .filter(|w| w[0] == name)
        .map(|w| w[1].as_str())
        .collect()
}

fn recording(f: &Fx) -> Rec {
    let rec = Rec {
        calls: Arc::new(Mutex::new(Vec::new())),
        containers: Arc::new(Mutex::new(Vec::new())),
        uploads_before_sign: Arc::new(Mutex::new(Vec::new())),
        sign: Arc::new(Mutex::new(Sign::Ok)),
    };
    let calls = rec.calls.clone();
    let containers = rec.containers.clone();
    let order = rec.uploads_before_sign.clone();
    let sign = rec.sign.clone();
    let mock = Arc::downgrade(&f.mock);
    *f.mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| {
        calls.lock().unwrap().push(args.to_vec());
        let unknown = || BridgeError::SubprocessFailed {
            rc: 2,
            stderr: format!("unknown subcommand {:?}\n", args.first().cloned().unwrap_or_default()),
        };
        match (args.first().map(String::as_str), args.get(1).map(String::as_str)) {
            (Some("sign-freshness"), _) => {
                if let Some(m) = mock.upgrade() {
                    order.lock().unwrap().push(m.publish_freshness_calls.lock().unwrap().len());
                }
                match sign.lock().unwrap().clone() {
                    Sign::TooOld => Err(unknown()),
                    Sign::Fail(rc, code) => Err(BridgeError::SubprocessFailed {
                        rc,
                        stderr: format!("{}\n", json!({"ok":false,"verb":"sign-freshness","code":code})),
                    }),
                    Sign::Ok => {
                        let now: i64 = flag(args, "--now-unix").unwrap().parse().unwrap();
                        let ttl: i64 = flag(args, "--ttl-hours").unwrap().parse().unwrap();
                        let seq: u64 = flag(args, "--sequence").unwrap().parse().unwrap();
                        let url = flag(args, "--current-signed-url").unwrap_or("");
                        let out = flag(args, "--out-file").unwrap();
                        let doc = json!({
                            "current_bundle_sha256": flag(args, "--current-bundle-sha256").unwrap(),
                            "current_signed_url": url,
                            "kind": "daal/freshness-v2",
                            "last_modified": rfc(now),
                            "mirrors": flags(args, "--mirror"),
                            "not_after": rfc(now + ttl * 3600),
                            "relay_pack_id": flag(args, "--relay-pack-id").unwrap(),
                            "sequence": seq,
                            "supersedes": flags(args, "--supersedes"),
                        });
                        std::fs::write(out, doc.to_string()).unwrap();
                        Ok(json!({"ok":true,"verb":"sign-freshness",
                            "relay_pack_id": flag(args, "--relay-pack-id").unwrap(),
                            "sequence": seq, "last_modified": rfc(now),
                            "not_after": rfc(now + ttl * 3600), "notes_only": url.is_empty(),
                            "pack_inline": true, "doc_bytes": 2048, "pack_bytes": 0,
                            "pack_max": 47010, "signed_doc_path": out})
                        .to_string()
                        .into_bytes())
                    }
                }
            }
            (Some("note-gittag"), Some("check")) => Ok(check_ok().to_string().into_bytes()),
            (Some("note-gittag"), Some("publish")) => {
                let creds: Value = serde_json::from_slice(stdin).unwrap_or(Value::Null);
                let c = creds
                    .get("container_path")
                    .and_then(Value::as_str)
                    .map(|p| serde_json::from_slice::<Value>(&std::fs::read(p).unwrap()).unwrap());
                containers.lock().unwrap().push(c);
                Ok(publish_ok(creds["seq"].as_u64().unwrap_or(1)).to_string().into_bytes())
            }
            _ => Err(unknown()),
        }
    }));
    rec
}

// ------------------------------------------------------------ fixtures

/// A stand-in for a signed pack: a zip whose manifest names its end
/// date, and `pad` bytes that do not compress.
fn pack_bytes(expires_at: &str, pad: usize) -> Vec<u8> {
    use std::io::Write;
    let opt = zip::write::FileOptions::default().compression_method(zip::CompressionMethod::Stored);
    let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
    zw.start_file("manifest.json", opt).unwrap();
    zw.write_all(json!({"bundle":{"id":"b-test","expires_at":expires_at}}).to_string().as_bytes())
        .unwrap();
    if pad > 0 {
        let mut x: u32 = 7;
        let noise: Vec<u8> = (0..pad)
            .map(|_| {
                x = x.wrapping_mul(1_103_515_245).wrapping_add(12_345);
                (x >> 16) as u8
            })
            .collect();
        zw.start_file("pad", opt).unwrap();
        zw.write_all(&noise).unwrap();
    }
    zw.finish().unwrap().into_inner()
}

/// Put `bytes` where the app signs packs, and record it as the signed one.
fn stage_pack(f: &Fx, op: i64, bytes: &[u8]) -> String {
    let sha = hex::encode(sha2::Sha256::digest(bytes));
    std::fs::write(crate::freshness::default_signed_pack_path(&f.ctx, op), bytes).unwrap();
    f.ctx.db.record_signed_sbp(op, &sha, "rp-doc-test", 1).unwrap();
    sha
}

fn write_doc(f: &Fx, op: i64, sha: &str, url: &str, not_after: i64) {
    let doc = json!({"current_bundle_sha256": sha, "current_signed_url": url,
                     "not_after": rfc(not_after), "sequence": 1});
    std::fs::write(crate::freshness::note_document_path(&f.ctx, op), doc.to_string()).unwrap();
}

fn gittag(f: &Fx, op: i64) -> NotesDetail {
    detail_of(&row_for(&f.ctx, op, AddonKind::Gittag).unwrap().unwrap())
}

fn last_sequence(f: &Fx, op: i64) -> i64 {
    f.ctx.db.get(op).unwrap().freshness_last_sequence
}

/// A built relay with a real-looking signed pack and no mirror, its
/// GitHub switch turned on.
fn relay_on(f: &Fx) -> (i64, String) {
    let op = relay(f);
    let sha = stage_pack(f, op, &pack_bytes(LIVE, 4000));
    connect_github(f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    (op, sha)
}

fn two_mirrors(f: &Fx, op: i64) {
    for input in [
        crate::freshness::FreshnessEndpointInput {
            kind: "r2".into(),
            public_url: "https://r2.example.com/f.json".into(),
            account_id: "acc".into(),
            bucket: "b".into(),
            object_key: "f.json".into(),
            access_key_id: "AKID".into(),
            secret_access_key: "r2-secret-test".into(),
            ..Default::default()
        },
        crate::freshness::FreshnessEndpointInput {
            kind: "ghpages".into(),
            public_url: "https://o.github.io/r/f.json".into(),
            gh_owner: "o".into(),
            gh_repo: "r".into(),
            gh_path: "f.json".into(),
            gh_pat: "gh-pat-test".into(),
            ..Default::default()
        },
    ] {
        crate::freshness::add_endpoint(&f.ctx, op, input).unwrap();
    }
    crate::freshness::set_pack_url(&f.ctx, op, PACK_URL).unwrap();
}

const GOOGLE_URL: &str = "https://script.google.com/macros/s/AKfy-test/exec?k=abc";

/// The Google channel as the relay's only mirror, with its write key.
fn google_only(f: &Fx, op: i64) {
    crate::freshness::set_appsscript_endpoint(&f.ctx, op, GOOGLE_URL).unwrap();
    let id = addons::insert(
        &f.ctx,
        &NewAddon {
            operator_id: op,
            kind: Some(AddonKind::Google),
            state: Some(AddonState::Ready),
            ..Default::default()
        },
    )
    .unwrap();
    let alias = addons::secret_alias(id, AddonKind::Google);
    custody_put(&f.ctx, &alias, &[7u8; 32]).unwrap();
    addons::set_secret_alias(&f.ctx, id, &alias).unwrap();
}

// ------------------------------------------------------------ B1, B4, B6

/// The case the whole section is for: a relay with no mirror and a
/// GitHub switch. Turning the switch on signs a notes-only document
/// first (B4), and the first note carries it with the pack.
#[test]
fn a_relay_with_no_mirror_gets_a_real_note_from_its_first_write() {
    let f = fx();
    let rec = recording(&f);
    let (op, sha) = relay_on(&f);

    let signs = rec.signs();
    assert_eq!(signs.len(), 1, "one event before the first write");
    let a = &signs[0];
    assert_eq!(flag(a, "--ttl-hours"), Some("360"));
    assert_eq!(flag(a, "--sequence"), Some(NOW.to_string().as_str()));
    assert_eq!(flag(a, "--min-sequence"), Some("0"), "always passed, 0 at the first event");
    assert_eq!(flag(a, "--now-unix"), Some(NOW.to_string().as_str()));
    assert_eq!(flag(a, "--current-bundle-sha256"), Some(sha.as_str()));
    assert!(flag(a, "--current-signed-url").is_none(), "no address: notes-only");
    assert!(flag(a, "--mirror").is_none(), "no mirror: none named");
    let pack_path = crate::freshness::default_signed_pack_path(&f.ctx, op);
    assert_eq!(flag(a, "--pack-file"), Some(pack_path.to_string_lossy().as_ref()));
    assert!(flag(a, "--out-file").unwrap().ends_with(&format!("freshness-note.{op}.json.new")));
    let key = PathBuf::from(flag(a, "--root-priv-file").unwrap());
    assert!(!key.exists(), "the key file is wiped after the event");
    assert!(crate::freshness::note_document_path(&f.ctx, op).exists());
    assert!(!PathBuf::from(flag(a, "--out-file").unwrap()).exists(), "renamed over the kept one");
    assert!(f.mock.publish_freshness_calls.lock().unwrap().is_empty(), "no mirror: no upload");
    assert_eq!(last_sequence(&f, op), NOW);

    let d = gittag(&f, op);
    assert!(d.carried_document, "{d:?}");
    assert_eq!((d.filler_reason.as_str(), d.sign_code.as_str()), ("", ""));
    let writes = rec.writes();
    assert_eq!(writes.len(), 1);
    let c = writes[0].clone().expect("a container, not filler");
    assert_eq!(B64.decode(c["pack"].as_str().unwrap()).unwrap(), std::fs::read(&pack_path).unwrap());
    let doc: Value = serde_json::from_slice(&B64.decode(c["freshness"].as_str().unwrap()).unwrap()).unwrap();
    assert_eq!(doc["current_signed_url"], "");
    assert!(c.get("standby_key").is_none());

    // The next event, the clock held still: S + 1, and the report says
    // what happened (B6).
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(r.blocked_reason, "", "{r:?}");
    assert!(r.note_signed);
    assert_eq!(r.note_sign_code, "");
    assert_eq!(r.mirrors_skipped, "no_pack_url");
    assert_eq!((r.min_mirrors, r.succeeded), (0, 0));
    assert!(r.results.is_empty());
    assert_eq!(r.sequence, NOW as u64 + 1);
    assert_eq!(r.not_after, rfc(NOW + 360 * 3600));
    let a = rec.signs().last().unwrap().clone();
    assert_eq!(flag(&a, "--sequence"), Some((NOW + 1).to_string().as_str()));
    assert_eq!(flag(&a, "--min-sequence"), Some(NOW.to_string().as_str()));
    assert_eq!(rec.writes().len(), 2, "the event writes the notes at its end");
}

/// B1 step 2: with neither a note switch nor an upload, today's words in
/// today's order, nothing signed, no sequence spent.
#[test]
fn with_neither_notes_nor_upload_nothing_is_signed_and_no_number_spent() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!((r.blocked_reason.as_str(), r.mirrors_skipped.as_str()), ("no_pack_url", ""));
    crate::freshness::set_pack_url(&f.ctx, op, PACK_URL).unwrap();
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(r.blocked_reason, "too_few_providers");
    assert!(!r.note_signed && r.note_sign_code.is_empty());
    assert!(rec.signs().is_empty());
    assert_eq!(last_sequence(&f, op), 0);
}

/// B1 steps 4 and 5: the note document first, the upload after it
/// whatever it answered, both at one sequence; a failed signing keeps
/// the older document, which is still true and still carried.
#[test]
fn the_note_is_signed_first_and_the_upload_runs_whatever_it_answered() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    let sha = stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();

    let a = rec.signs()[0].clone();
    assert_eq!(*rec.uploads_before_sign.lock().unwrap(), vec![0], "signed before the upload");
    assert_eq!(flag(&a, "--current-signed-url"), Some(PACK_URL));
    assert_eq!(
        flags(&a, "--mirror"),
        vec!["r2=https://r2.example.com/f.json", "ghpages=https://o.github.io/r/f.json"]
    );
    {
        let pf = f.mock.publish_freshness_calls.lock().unwrap();
        assert_eq!(pf.len(), 1);
        assert_eq!(pf[0].sequence.to_string(), flag(&a, "--sequence").unwrap(), "one sequence");
        assert_eq!(pf[0].min_sequence, 0);
        assert_eq!(pf[0].current_signed_url, PACK_URL);
    }

    rec.set(Sign::Fail(1, "io"));
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(!r.note_signed);
    assert_eq!(r.note_sign_code, "io");
    assert_eq!((r.blocked_reason.as_str(), r.mirrors_skipped.as_str()), ("", ""));
    assert_eq!((r.succeeded, r.min_mirrors), (2, 2), "the upload still ran");
    assert_eq!(f.mock.publish_freshness_calls.lock().unwrap().len(), 2);
    let d = gittag(&f, op);
    assert_eq!(d.sign_code, "io");
    assert!(d.carried_document, "the older document still names the pack and is still carried");
    assert_eq!(d.filler_reason, "");
    let doc: Value =
        serde_json::from_slice(&std::fs::read(crate::freshness::note_document_path(&f.ctx, op)).unwrap())
            .unwrap();
    assert_eq!(doc["current_bundle_sha256"], sha.as_str());

    // A signing that goes through clears the code.
    rec.set(Sign::Ok);
    crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(gittag(&f, op).sign_code, "");
}

/// The counter (§6.1, "One counter"): the first call signs, the second
/// fails, the clock is held still, and the next event is S + 1.
#[test]
fn the_counter_moves_on_after_a_signed_note_and_a_failed_upload() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    connect_github(&f);
    *f.mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: network".into()));
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    assert_eq!(rec.signs().len(), 1);
    assert_eq!(last_sequence(&f, op), NOW, "recorded before the first call");

    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(r.note_signed);
    assert!(r.results.iter().all(|o| !o.ok));
    let a = rec.signs().last().unwrap().clone();
    assert_eq!(flag(&a, "--sequence"), Some((NOW + 1).to_string().as_str()));
    assert_eq!(flag(&a, "--min-sequence"), Some(NOW.to_string().as_str()));
    let pf = f.mock.publish_freshness_calls.lock().unwrap();
    assert_eq!((pf[1].sequence, pf[1].min_sequence), (NOW as u64 + 1, NOW as u64));
}

/// The counter when both calls fail.
#[test]
fn the_counter_moves_on_when_both_calls_fail() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    connect_github(&f);
    rec.set(Sign::Fail(1, "io"));
    *f.mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: network".into()));
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    assert_eq!(last_sequence(&f, op), NOW);

    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(r.note_sign_code, "io");
    let a = rec.signs().last().unwrap().clone();
    assert_eq!(flag(&a, "--sequence"), Some((NOW + 1).to_string().as_str()));
    assert_eq!(flag(&a, "--min-sequence"), Some(NOW.to_string().as_str()));
    let pf = f.mock.publish_freshness_calls.lock().unwrap();
    assert_eq!((pf[1].sequence, pf[1].min_sequence), (NOW as u64 + 1, NOW as u64));
    assert_eq!(last_sequence(&f, op), NOW + 1);
}

/// With the signed pack not at the app's own path there is nothing to
/// sign beside: no helper call, no number spent, and the reason is kept.
#[test]
fn a_missing_pack_file_signs_nothing_and_says_so() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    let _ = std::fs::remove_file(crate::freshness::default_signed_pack_path(&f.ctx, op));
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!((r.blocked_reason.as_str(), r.note_sign_code.as_str()), ("sign_failed", "pack_missing"));
    assert!(rec.signs().is_empty());
    assert_eq!(last_sequence(&f, op), 0);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.filler_reason.as_str()), ("pack_missing", "sign_failed"));
    assert!(!d.carried_document);

    // The app-open pass does not try again while the file is still not
    // there: nothing changed, and each try is a full write.
    let writes = rec.writes().len();
    f.now.fetch_add(RETRY_AFTER_SECONDS * 3, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(last_sequence(&f, op), 0, "no event for a pack that is not there");
    assert_eq!(rec.writes().len(), writes, "and no note write this epoch");
    // The signed pack is back: the next pass signs beside it.
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), 1);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.filler_reason.as_str()), ("", ""));
    assert!(d.carried_document);
}

/// The same for a relay that can upload: a missing pack is not a reason
/// to publish to the mirrors and spend a number on every app open.
#[test]
fn a_missing_pack_file_is_not_retried_on_every_app_open_of_a_relay_with_mirrors() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    let _ = std::fs::remove_file(crate::freshness::default_signed_pack_path(&f.ctx, op));
    two_mirrors(&f, op);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    assert_eq!(gittag(&f, op).sign_code, "pack_missing");
    let (seq, uploads) = (last_sequence(&f, op), f.mock.publish_freshness_calls.lock().unwrap().len());
    for _ in 0..3 {
        f.now.fetch_add(RETRY_AFTER_SECONDS * 2, Ordering::SeqCst);
        tick(&f.ctx).unwrap();
    }
    assert_eq!(last_sequence(&f, op), seq, "no number spent");
    assert_eq!(f.mock.publish_freshness_calls.lock().unwrap().len(), uploads, "no upload");
}

/// B1: a mirror credential gone from custody fails the upload, never
/// the note. The note document is still signed and carried, and the
/// mirror rows say the upload failed.
#[test]
fn a_mirror_key_missing_from_custody_still_signs_and_writes_the_note() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    let uploads = f.mock.publish_freshness_calls.lock().unwrap().len();

    // As after a custody reset: the first mirror's key is gone.
    let eps = f.ctx.db.list_freshness_endpoints(op).unwrap();
    f.ctx.custody.forget(&eps[0].secret_alias).unwrap();

    let (s0, w0) = (rec.signs().len(), rec.writes().len());
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(r.note_signed, "{r:?}");
    assert_eq!(rec.signs().len(), s0 + 1, "the note document was signed");
    assert_eq!(rec.writes().len(), w0 + 1, "and the note written");
    assert!(rec.writes().last().unwrap().is_some(), "carrying a container");
    assert_eq!(
        f.mock.publish_freshness_calls.lock().unwrap().len(),
        uploads,
        "no upload without its key"
    );
    assert_eq!(r.results.len(), 2);
    assert!(r.results.iter().all(|o| !o.ok && !o.detail.is_empty()), "{r:?}");
    assert_eq!((r.succeeded, r.min_mirrors), (0, 2));
    for ep in f.ctx.db.list_freshness_endpoints(op).unwrap() {
        assert!(!ep.last_publish_ok, "the mirror row says the upload failed");
    }
    assert!(gittag(&f, op).carried_document);
}

/// B6 for a pack that names mirrors: a note signed alone while no
/// mirror got anything is not "published". People whose files reach
/// only the mirrors learn nothing, so the callers must not say nobody
/// needs a new file.
#[test]
fn a_resign_whose_mirrors_got_nothing_is_not_published_even_with_a_note() {
    let f = fx();
    let rec = recording(&f);
    *f.mock.bind_writes_pack.lock().unwrap() = true;
    let op = relay(&f);
    two_mirrors(&f, op);
    // The mirrors meet the floor, but there is no pack address.
    f.ctx.db.set_freshness_pack_url(op, "").unwrap();
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();

    let out = crate::relay_identity::resign_and_republish(
        &f.ctx,
        op,
        crate::relay_identity::Freshness::AllowCached,
        &mut |_| {},
    )
    .unwrap();
    assert!(
        !crate::freshness::parse_mirrors_json(&f.ctx.db.get(op).unwrap().freshness_mirrors_in_pack).is_empty(),
        "the pack names the mirrors"
    );
    assert!(!rec.signs().is_empty(), "the note document is still signed");
    assert!(!out.refresh_note_published);
    assert_eq!(out.refresh_note_problem, "no_pack_url");

    // A second re-sign: the files people hold now name the mirrors.
    let out = crate::relay_identity::resign_and_republish(
        &f.ctx,
        op,
        crate::relay_identity::Freshness::AllowCached,
        &mut |_| {},
    )
    .unwrap();
    assert!(out.prior_pack_had_refresh_addresses);
    assert!(!out.refresh_note_published);
    assert_eq!(out.refresh_note_problem, "no_pack_url");
}

/// B6: a pack that does not fit beside a notes-only document. The
/// switch says so, and the app-open pass does not try again for it.
#[test]
fn a_pack_too_big_for_a_note_is_named_and_not_tried_again() {
    let f = fx();
    let rec = recording(&f);
    rec.set(Sign::Fail(3, "pack_too_big"));
    let (op, _) = relay_on(&f);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.filler_reason.as_str()), ("pack_too_big", "pack_too_big"));
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!((r.blocked_reason.as_str(), r.note_sign_code.as_str()), ("pack_too_big", "pack_too_big"));

    let n = rec.signs().len();
    f.now.fetch_add(RETRY_AFTER_SECONDS * 3, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n, "nothing changed since the last try");
}

/// B5: a helper with no `sign-freshness` is an app to update, never a
/// quiet filler.
#[test]
fn a_helper_without_the_verb_says_the_app_is_too_old() {
    let f = fx();
    let rec = recording(&f);
    rec.set(Sign::TooOld);
    let (op, _) = relay_on(&f);
    assert_eq!(row_for(&f.ctx, op, AddonKind::Gittag).unwrap().unwrap().state, AddonState::Ready);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.filler_reason.as_str()), ("helper_too_old", "sign_failed"));
    let e = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with(E_DEPLOY_TOO_OLD), "{e}");
}

/// B4 in the app-open pass: a switch on before this build (no note
/// document) gets a real note, written once; an expired document is
/// signed again; a failed signing waits a while.
#[test]
fn the_app_open_pass_signs_a_missing_or_expired_document_and_writes_once() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    assert_eq!(tick(&f.ctx).unwrap(), NotesTickReport { written: 0, failed: 0, packs_seen: 0 });

    // As after an update from a build that kept no note document.
    std::fs::remove_file(crate::freshness::note_document_path(&f.ctx, op)).unwrap();
    let (s0, w0) = (rec.signs().len(), rec.writes().len());
    assert_eq!(tick(&f.ctx).unwrap(), NotesTickReport { written: 1, failed: 0, packs_seen: 0 });
    assert_eq!(rec.signs().len(), s0 + 1);
    assert_eq!(rec.writes().len(), w0 + 1, "the event writes the relay; the pass does not again");
    assert!(rec.writes().last().unwrap().is_some());
    assert!(gittag(&f, op).carried_document);

    // Fifteen days and a bit: the document expired, signed again.
    f.now.fetch_add(361 * 3600, Ordering::SeqCst);
    assert!(!has_usable_note_document(&f.ctx, op));
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), s0 + 2);
    assert!(has_usable_note_document(&f.ctx, op));

    // A failed signing is tried again a while after the last try.
    std::fs::remove_file(crate::freshness::note_document_path(&f.ctx, op)).unwrap();
    rec.set(Sign::Fail(1, "io"));
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), s0 + 3);
    assert_eq!(gittag(&f, op).filler_reason, "sign_failed");
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), s0 + 3, "not straight away");
    f.now.fetch_add(RETRY_AFTER_SECONDS, Ordering::SeqCst);
    rec.set(Sign::Ok);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), s0 + 4);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.filler_reason.as_str()), ("", ""));
    assert!(d.carried_document);
}

// ------------------------------------------------------------ B2

/// B2: signing the pack again publishes for a relay whose only carrier
/// is the GitHub note, and not for a relay with neither.
#[test]
fn a_resign_publishes_when_the_note_is_the_only_carrier() {
    let f = fx();
    let rec = recording(&f);
    *f.mock.bind_writes_pack.lock().unwrap() = true;
    let op = relay(&f);
    let bare = relay(&f);

    let out = crate::relay_identity::resign_and_republish(
        &f.ctx,
        bare,
        crate::relay_identity::Freshness::AllowCached,
        &mut |_| {},
    )
    .unwrap();
    assert!(!out.refresh_note_published);
    assert!(rec.signs().is_empty(), "no mirror and no switch: nothing to publish");

    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    let n = rec.signs().len();
    let out = crate::relay_identity::resign_and_republish(
        &f.ctx,
        op,
        crate::relay_identity::Freshness::AllowCached,
        &mut |_| {},
    )
    .unwrap();
    assert!(out.refresh_note_published, "{:?}", out.refresh_note_problem);
    assert_eq!(rec.signs().len(), n + 1);
    let a = rec.signs().last().unwrap().clone();
    assert_eq!(flag(&a, "--current-bundle-sha256"), Some(out.sbp_sha256.as_str()));
    assert!(gittag(&f, op).carried_document);
    // FILE-LIFE: every pack is signed for 180 days.
    assert!(f.mock.bind_calls.lock().unwrap().iter().all(|c| c.expiry_days == 180));
}

// ------------------------------------------------------------ §6.7

/// GOOGLE-ONLY: the pack names the channel, and the event uploads to it
/// with no pack address, the pack riding in the channel's container.
#[test]
fn a_google_only_relay_names_the_channel_and_publishes_without_an_address() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    google_only(&f, op);
    assert_eq!(
        crate::freshness::mirror_args(&f.ctx, op).unwrap(),
        vec![format!("appsscript={GOOGLE_URL}")]
    );
    crate::commands::sign_relaypack(
        &f.ctx,
        op,
        crate::phase::RELAYPACK_PHASE,
        &f.ctx.staging_dir,
        "pub",
        &mut |_| {},
    )
    .unwrap();
    assert_eq!(
        f.mock.bind_freshness_mirrors.lock().unwrap().last().unwrap(),
        &vec![format!("appsscript={GOOGLE_URL}")]
    );
    assert_eq!(f.mock.bind_calls.lock().unwrap().last().unwrap().expiry_days, 180);

    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!((r.blocked_reason.as_str(), r.mirrors_skipped.as_str()), ("", ""), "{r:?}");
    assert_eq!((r.succeeded, r.min_mirrors), (1, 1));
    {
        let pf = f.mock.publish_freshness_calls.lock().unwrap();
        let c = pf.last().unwrap();
        assert_eq!(c.current_signed_url, "", "no address: the flag is left out");
        assert_eq!(c.appsscript_pack, Some(crate::freshness::default_signed_pack_path(&f.ctx, op)));
        assert_eq!(c.mirrors, vec![format!("appsscript={GOOGLE_URL}")]);
        assert!(c.uploaded && c.appsscript_key_staged);
    }

    // The helper's pack_too_big line becomes the reason.
    *f.mock.publish_freshness_error.lock().unwrap() =
        Some((3, "publish-freshness: pack_too_big pack_bytes=70000 pack_max=60000\n".into()));
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(r.blocked_reason, "pack_too_big");
    *f.mock.publish_freshness_error.lock().unwrap() = None;

    // Without the pack at hand there is nothing to carry: as before.
    std::fs::remove_file(crate::freshness::default_signed_pack_path(&f.ctx, op)).unwrap();
    let n = f.mock.publish_freshness_calls.lock().unwrap().len();
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert_eq!(r.blocked_reason, "no_pack_url");
    assert_eq!(f.mock.publish_freshness_calls.lock().unwrap().len(), n);
}

// ------------------------------------------------------------ B3, every row

/// Each `filler_reason` of §6.1, from `container()` itself, in B3's order.
#[test]
fn every_filler_reason_comes_from_the_files() {
    let f = fx();
    let _rec = recording(&f);
    let (op, sha) = relay_on(&f);
    let pack = crate::freshness::default_signed_pack_path(&f.ctx, op);
    let reason = |key: Option<&str>| container(&f.ctx, op, key).map(|_| ()).unwrap_err();

    // "": the full note carries the document, with the pack and a key.
    let c: Value = serde_json::from_slice(&container(&f.ctx, op, Some("KEY")).unwrap().0).unwrap();
    assert!(c.get("pack").is_some() && c["standby_key"] == "KEY");

    // no_signed_pack.
    let bare = crate::commands::store_cloud_token(&f.ctx, "hetzner", "hcloud-doc-test", None).unwrap();
    assert_eq!(container(&f.ctx, bare, None).unwrap_err(), "no_signed_pack");

    // signed_pack_changed: notes-only, and the file is not the signed one.
    let good = std::fs::read(&pack).unwrap();
    std::fs::write(&pack, b"somebody's personal file").unwrap();
    assert_eq!(reason(None), "signed_pack_changed");
    std::fs::remove_file(&pack).unwrap();
    assert_eq!(reason(None), "signed_pack_changed");
    // With an address the phone fetches it: the note is real, no pack.
    write_doc(&f, op, &sha, PACK_URL, NOW + 3600);
    let c: Value = serde_json::from_slice(&container(&f.ctx, op, None).unwrap().0).unwrap();
    assert!(c.get("pack").is_none());
    std::fs::write(&pack, &good).unwrap();

    // pack_expired: before any document question.
    let old = pack_bytes("2026-01-01T00:00:00Z", 10);
    let old_sha = stage_pack(&f, op, &old);
    write_doc(&f, op, &old_sha, "", NOW + 3600);
    assert_eq!(reason(None), "pack_expired");

    // pack_too_big: notes-only beside a pack that does not fit.
    let big_sha = stage_pack(&f, op, &pack_bytes(LIVE, 50_000));
    write_doc(&f, op, &big_sha, "", NOW + 3600);
    assert_eq!(reason(None), "pack_too_big");
    // The same with an address: real, the pack left out.
    write_doc(&f, op, &big_sha, PACK_URL, NOW + 3600);
    assert!(container(&f.ctx, op, None).is_ok());

    // document_expired, then no_document (none, or another pack's).
    write_doc(&f, op, &big_sha, PACK_URL, NOW - 1);
    assert_eq!(reason(None), "document_expired");
    write_doc(&f, op, &sha, PACK_URL, NOW + 3600);
    assert_eq!(reason(None), "no_document");
    std::fs::remove_file(crate::freshness::note_document_path(&f.ctx, op)).unwrap();
    assert_eq!(reason(None), "no_document");

    // The row's sign_code, when no usable document is left.
    let id = row_for(&f.ctx, op, AddonKind::Gittag).unwrap().unwrap().id;
    set_sign_code(&f.ctx, id, "pack_too_big");
    assert_eq!(reason(None), "pack_too_big");
    set_sign_code(&f.ctx, id, "io");
    assert_eq!(reason(None), "sign_failed");
    write_doc(&f, op, &big_sha, PACK_URL, NOW - 1);
    assert_eq!(reason(None), "sign_failed", "the code before an expired document");
    // A usable document wins over a failed later signing (B1 step 4).
    write_doc(&f, op, &big_sha, PACK_URL, NOW + 3600);
    assert!(container(&f.ctx, op, None).is_ok());
}

/// The container's bytes: members in alphabetical order, no spaces.
#[test]
fn the_container_is_built_in_one_fixed_order() {
    let got = String::from_utf8(container_bytes(b"D", Some(b"P"), Some("K"))).unwrap();
    assert_eq!(
        got,
        r#"{"freshness":"RA==","kind":"daal-refresh-v2","pack":"UA==","slot":"aaaaaaaaaaaaaaaa","standby_key":"K"}"#
    );
    let got = String::from_utf8(container_bytes(b"D", None, None)).unwrap();
    assert_eq!(got, r#"{"freshness":"RA==","kind":"daal-refresh-v2","slot":"aaaaaaaaaaaaaaaa"}"#);
}

// ------------------------------------------------------------ the shared vector

const VECTOR_DIR: &str = concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/../../../publisher/deploy/freshness/testdata/notes-only-v1/"
);

/// The shared vector. Missing is a failure: the directory is part of
/// the tree, and a run that skipped these three tests would pass
/// without the cross-lane proof they are for.
fn vector() -> Option<PathBuf> {
    let d = PathBuf::from(VECTOR_DIR);
    assert!(
        d.join("document.json").exists(),
        "the shared vector {VECTOR_DIR} is missing (lane 1A makes it)"
    );
    Some(d)
}

fn read(dir: &std::path::Path, name: &str) -> Vec<u8> {
    std::fs::read(dir.join(name)).unwrap_or_else(|e| panic!("{name}: {e}"))
}

/// The file's bytes without one final line feed.
fn trimmed_lf(mut b: Vec<u8>) -> Vec<u8> {
    if b.last() == Some(&b'\n') {
        b.pop();
    }
    b
}

/// 2026-12-07T12:00:00Z, e = 2970: the vector's signing time.
const VECTOR_NOW: i64 = 1_796_644_800;

/// §6.8: with `document.json` as the note document and `pack.sbp` as
/// the signed pack, `container()` returns `container-app.json` byte for
/// byte.
#[test]
fn vector_container_is_the_apps_byte_for_byte() {
    let Some(dir) = vector() else { return };
    let f = fx();
    f.now.store(VECTOR_NOW + 3600, Ordering::SeqCst);
    let op = relay(&f);
    stage_pack(&f, op, &read(&dir, "pack.sbp"));
    std::fs::write(crate::freshness::note_document_path(&f.ctx, op), read(&dir, "document.json")).unwrap();
    let got = container(&f.ctx, op, None).expect("the vector's note is real").0;
    let want = trimmed_lf(read(&dir, "container-app.json"));
    assert_eq!(String::from_utf8_lossy(&got), String::from_utf8_lossy(&want));
}

/// §6.8: for the vector's inputs the event builds exactly the argument
/// list of `sign-freshness.args.json`, its own three paths in place of
/// `{KEY}`, `{PACK}` and `{OUT}`.
#[test]
fn vector_argument_list_is_the_one_the_helper_was_run_with() {
    let Some(dir) = vector() else { return };
    let want: Vec<String> = serde_json::from_slice(&read(&dir, "sign-freshness.args.json")).unwrap();
    let pack = read(&dir, "pack.sbp");
    let id = flag(&want, "--relay-pack-id").unwrap().to_string();
    let sha = flag(&want, "--current-bundle-sha256").unwrap().to_string();
    let pub_hex = flag(&want, "--publisher-pub-hex").unwrap().to_string();
    let prev = flag(&want, "--supersedes").unwrap().to_string();
    assert_eq!(hex::encode(sha2::Sha256::digest(&pack)), sha, "pack.sbp is the pack the list names");

    let f = fx();
    let rec = recording(&f);
    f.now.store(VECTOR_NOW, Ordering::SeqCst);
    let op = relay(&f);
    connect_github(&f);
    std::fs::write(crate::freshness::default_signed_pack_path(&f.ctx, op), &pack).unwrap();
    f.ctx.db.record_signed_sbp(op, &sha, &id, VECTOR_NOW).unwrap();
    f.ctx.db.with_conn(|c| {
        c.execute("UPDATE operators SET publisher_pub_hex = ?1 WHERE id = ?2", rusqlite::params![pub_hex, op])
            .unwrap();
        c.execute("DELETE FROM signed_sbps WHERE operator_id = ?1", rusqlite::params![op]).unwrap();
        c.execute(
            "INSERT INTO signed_sbps (operator_id, signed_at_unix, sbp_path, sbp_sha256, relay_pack_id, route_count, active)
             VALUES (?1, ?2, '/vector/pack-prev.sbp', ?3, ?4, 1, 0)",
            rusqlite::params![op, VECTOR_NOW - 86_400, "a".repeat(64), prev],
        )
        .unwrap();
    });
    addons::insert(
        &f.ctx,
        &NewAddon {
            operator_id: op,
            kind: Some(AddonKind::Gittag),
            state: Some(AddonState::Ready),
            detail: Some(json!({"owner":"notes-person","repo":"abcdefghijkl"})),
            ..Default::default()
        },
    )
    .unwrap();

    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(r.note_signed, "{r:?}");
    let got = rec.signs().last().unwrap().clone();
    let key = flag(&got, "--root-priv-file").unwrap().to_string();
    let out = flag(&got, "--out-file").unwrap().to_string();
    let pack_path = crate::freshness::default_signed_pack_path(&f.ctx, op).to_string_lossy().into_owned();
    let got: Vec<String> = got
        .into_iter()
        .map(|a| {
            if a == key {
                "{KEY}".into()
            } else if a == pack_path {
                "{PACK}".into()
            } else if a == out {
                "{OUT}".into()
            } else {
                a
            }
        })
        .collect();
    assert_eq!(got, want);
}

/// §6.8: the answer type reads both pinned answers, and the bridge reads
/// the failing one off a non-zero exit.
#[test]
fn vector_answers_parse() {
    let Some(dir) = vector() else { return };
    let ok_bytes = read(&dir, "sign-freshness.ok.json");
    let ok: SignFreshnessAnswer = serde_json::from_slice(&ok_bytes).unwrap();
    assert!(ok.ok);
    assert_eq!(ok.verb, "sign-freshness");
    assert_eq!(ok.sequence, VECTOR_NOW as u64);
    assert_eq!(ok.not_after, "2026-12-22T12:00:00Z");
    assert!(ok.notes_only && ok.pack_inline);
    assert_eq!((ok.doc_bytes, ok.pack_max), (2048, 47_010));
    assert_eq!(ok.signed_doc_path, "{OUT}");

    let big_bytes = read(&dir, "sign-freshness.too-big.json");
    assert_eq!(
        String::from_utf8_lossy(&big_bytes),
        "{\"ok\":false,\"verb\":\"sign-freshness\",\"code\":\"pack_too_big\",\"pack_bytes\":47011,\"pack_max\":47010}\n"
    );
    let big: SignFreshnessAnswer = serde_json::from_slice(&big_bytes).unwrap();
    assert!(!big.ok);
    assert_eq!((big.code.as_str(), big.pack_bytes, big.pack_max), ("pack_too_big", 47_011, 47_010));

    // Through the bridge, as the helper answers: stdout on exit 0, and
    // stdout kept at the head of the failure text on exit 3.
    let f = fx();
    let replies = Arc::new(Mutex::new(vec![
        Err(BridgeError::SubprocessFailed { rc: 3, stderr: String::from_utf8(big_bytes).unwrap() }),
        Ok(ok_bytes),
    ]));
    *f.mock.addon_reply.lock().unwrap() = Some(Box::new(move |_, _| replies.lock().unwrap().pop().unwrap()));
    let p = PathBuf::from("/nonexistent");
    let args = crate::cli_bridge::SignFreshnessArgs {
        relay_pack_id: "rp",
        current_bundle_sha256: "00",
        publisher_pub_hex: "00",
        root_priv_path: Some(&p),
        subkey_priv_path: None,
        subkey_cert_path: None,
        pack_file: &p,
        out_file: &p,
        sequence: 1,
        min_sequence: 0,
        supersedes: &[],
        mirrors: &[],
        current_signed_url: "",
        ttl_hours: 360,
        now_unix: 1,
    };
    let a = run_sign_freshness(f.ctx.cli.as_ref(), &args).unwrap();
    assert_eq!(a.pack_max, 47_010);
    match run_sign_freshness(f.ctx.cli.as_ref(), &args) {
        Err(SignFreshnessFail::Answer(a)) => {
            assert_eq!((a.code.as_str(), a.pack_bytes), ("pack_too_big", 47_011))
        }
        other => panic!("{other:?}"),
    }
}

// ------------------------------------------------------------ D-B, 2026-12-09

/// A relay whose GitHub note is its only way to tell people, with an old
/// address kept after a move (files that name no refresh address).
fn keep_an_old_address(f: &Fx, op: i64) {
    f.ctx
        .db
        .add_kept_address(
            op,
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
}

/// D-B. A note confirms the update only when the pack rode inside it.
/// A pack too big for a note, with a pack address: the note names the
/// address and goes out, the row says the pack was not inside, the old
/// address is not safe, and the card asks for new files (no note write
/// can ever carry this pack).
#[test]
fn a_note_without_the_pack_inside_confirms_nothing() {
    let f = fx();
    let _rec = recording(&f);
    let (op, _) = relay_on(&f);
    keep_an_old_address(&f, op);
    let d = gittag(&f, op);
    assert!(d.carried_document);
    assert_eq!(d.carried_pack_inside, Some(true), "the first note carries the pack");
    assert!(crate::commands::update_confirmed_out(&f.ctx, op, Some(&[])));

    let big_sha = stage_pack(&f, op, &pack_bytes(LIVE, 50_000));
    write_doc(&f, op, &big_sha, PACK_URL, NOW + 3600);
    let (_, _, inside, _) = container(&f.ctx, op, None).unwrap();
    assert!(!inside);
    let w = write_relay_facts(&f.ctx, op).gittag.unwrap();
    assert!(w.ok && w.had_container && !w.pack_inside, "{w:?}");
    let d = gittag(&f, op);
    assert!(d.carried_document && d.last_error.is_empty());
    assert!(d.carried_pack_sha.eq_ignore_ascii_case(&big_sha), "a note for the current pack");
    assert_eq!(d.carried_pack_inside, Some(false));
    assert!(!crate::commands::update_confirmed_out(&f.ctx, op, Some(&[])));
    let card = crate::commands::kept_address_summaries(&f.ctx, op).unwrap();
    assert!(!card[0].safe_to_release);
    assert_eq!(card[0].wait_on, "none");
}

/// D-B, a row written by a build before `carried_pack_inside`: the fact
/// is absent, so the note confirms nothing and the card waits on GitHub.
/// The app-open pass writes the note once at the next open (not a week
/// later), the write records the fact, and the address turns safe.
#[test]
fn a_note_row_from_before_the_pack_fact_turns_safe_after_the_next_write() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    keep_an_old_address(&f, op);
    let row = row_for(&f.ctx, op, AddonKind::Gittag).unwrap().unwrap();
    let mut v = row.detail.clone();
    v.as_object_mut().unwrap().remove("carried_pack_inside");
    crate::addons::set_detail(&f.ctx, row.id, &v).unwrap();
    let d = gittag(&f, op);
    assert_eq!(d.carried_pack_inside, None);
    assert!(!crate::commands::update_confirmed_out(&f.ctx, op, Some(&[])));
    let card = crate::commands::kept_address_summaries(&f.ctx, op).unwrap();
    assert!(!card[0].safe_to_release);
    assert_eq!(card[0].wait_on, "github");

    // Due now, though its epoch is current and its last write went
    // through; with the fact present it is not.
    let now = (f.ctx.clock)();
    assert!(due(&d, now));
    assert!(!due(&NotesDetail { carried_pack_inside: Some(true), ..d.clone() }, now));
    let w0 = rec.writes().len();
    assert_eq!(tick(&f.ctx).unwrap(), NotesTickReport { written: 1, failed: 0, packs_seen: 0 });
    assert_eq!(rec.writes().len(), w0 + 1);
    assert_eq!(gittag(&f, op).carried_pack_inside, Some(true));
    assert!(crate::commands::update_confirmed_out(&f.ctx, op, Some(&[])));
    assert!(crate::commands::kept_address_summaries(&f.ctx, op).unwrap()[0].safe_to_release);
    // Written once: the next open writes nothing.
    assert_eq!(tick(&f.ctx).unwrap(), NotesTickReport { written: 0, failed: 0, packs_seen: 0 });
}

// ------------------------------------------------------------ H3-RACE

/// Review H3-RACE: in the middle of a move the relay's pack is already the
/// new one, and the move may still undo itself. The app-open pass skips a
/// relay whose lock a move holds: it neither signs nor writes for it, and
/// does not wait. Once the move lets go, the next pass sends as before.
#[test]
fn the_app_open_pass_skips_a_relay_a_move_is_changing() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    assert_eq!(tick(&f.ctx).unwrap(), NotesTickReport::default());
    // As sign_relaypack_with leaves it during a move.
    let new_sha = stage_pack(&f, op, &pack_bytes(LIVE, 4100));
    let (s0, w0) = (rec.signs().len(), rec.writes().len());
    let (held_tx, held_rx) = std::sync::mpsc::channel();
    let (go_tx, go_rx) = std::sync::mpsc::channel::<()>();
    let c = f.ctx.clone();
    let mover = std::thread::spawn(move || {
        let _g = crate::relay_lock::hold(&c, op);
        held_tx.send(()).unwrap();
        go_rx.recv().unwrap();
    });
    held_rx.recv().unwrap();
    // On a thread of its own, so a pass that waits fails here and does
    // not hang the suite.
    let c = f.ctx.clone();
    let (done_tx, done_rx) = std::sync::mpsc::channel();
    let pass = std::thread::spawn(move || done_tx.send(tick(&c).unwrap()).unwrap());
    let mid_move = done_rx.recv_timeout(std::time::Duration::from_secs(20));
    let counts = (rec.signs().len(), rec.writes().len());
    go_tx.send(()).unwrap();
    mover.join().unwrap();
    pass.join().unwrap();
    assert_eq!(mid_move.expect("the pass waited for the move"), NotesTickReport::default());
    assert_eq!(counts, (s0, w0), "nothing signed or written mid-move");
    assert_eq!(tick(&f.ctx).unwrap().written, 1);
    assert_eq!((rec.signs().len(), rec.writes().len()), (s0 + 1, w0 + 1));
    assert_eq!(flag(rec.signs().last().unwrap(), "--current-bundle-sha256"), Some(new_sha.as_str()));
}

// ------------------------------------------------------------ wave 7 (L4)

/// A note document for `sha` signed at `at`, as the helper writes one.
fn write_fresh_doc(f: &Fx, op: i64, sha: &str, at: i64) {
    let doc = json!({"current_bundle_sha256": sha, "current_signed_url": "",
                     "last_modified": rfc(at), "not_after": rfc(at + 360 * 3600), "sequence": at});
    std::fs::write(crate::freshness::note_document_path(&f.ctx, op), doc.to_string()).unwrap();
}

/// LAD-5 (§6.3): the app-open pass signs the note document again once it
/// is a day old, not only once it expired, and only once.
#[test]
fn a_note_document_older_than_a_day_is_signed_again() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    let n = rec.signs().len();
    f.now.fetch_add(23 * 3600, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n, "not a day old yet");
    f.now.fetch_add(2 * 3600, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1, "a day old: signed again");
    let a = rec.signs().last().unwrap().clone();
    assert_eq!(flag(&a, "--now-unix"), Some((NOW + 25 * 3600).to_string().as_str()));
    assert!(gittag(&f, op).carried_document);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1, "once");
}

/// PUB-5: a helper without `sign-freshness` is not asked again every 10
/// minutes. The pass tries again once the helper changed (the app was
/// updated).
#[test]
fn a_helper_too_old_is_tried_again_only_after_the_helper_changed() {
    let f = fx();
    let rec = recording(&f);
    rec.set(Sign::TooOld);
    let (op, _) = relay_on(&f);
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.sign_failed_with.as_str()), ("helper_too_old", "mock-helper-1"));
    let n = rec.signs().len();
    for _ in 0..3 {
        f.now.fetch_add(RETRY_AFTER_SECONDS * 2, Ordering::SeqCst);
        tick(&f.ctx).unwrap();
    }
    assert_eq!(rec.signs().len(), n, "the same helper cannot answer otherwise");

    *f.mock.helper_identity.lock().unwrap() = "mock-helper-2".into();
    rec.set(Sign::Ok);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1, "another helper: tried again");
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.sign_failed_with.as_str()), ("", ""));
    assert!(d.carried_document);
}

/// PUB-5: `pack_mismatch` waits for another signed pack.
#[test]
fn a_pack_mismatch_is_tried_again_only_for_another_pack() {
    let f = fx();
    let rec = recording(&f);
    rec.set(Sign::Fail(4, "pack_mismatch"));
    let (op, sha) = relay_on(&f);
    let d = gittag(&f, op);
    assert_eq!(d.sign_code, "pack_mismatch");
    assert_eq!(d.sign_failed_with, sha);
    let n = rec.signs().len();
    for _ in 0..3 {
        f.now.fetch_add(RETRY_AFTER_SECONDS * 2, Ordering::SeqCst);
        tick(&f.ctx).unwrap();
    }
    assert_eq!(rec.signs().len(), n);

    rec.set(Sign::Ok);
    let new_sha = stage_pack(&f, op, &pack_bytes(LIVE, 4100));
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1);
    assert_eq!(flag(rec.signs().last().unwrap(), "--current-bundle-sha256"), Some(new_sha.as_str()));
}

/// KEPT-NOTE-OTHER-PACK-WAIT: a GitHub row whose last good write carried
/// a document for another pack is written at the next pass, not in the
/// next week, when a usable document for the current pack is there.
#[test]
fn a_note_written_for_another_pack_is_written_again_at_once() {
    let f = fx();
    let rec = recording(&f);
    let (op, old_sha) = relay_on(&f);
    assert!(gittag(&f, op).carried_pack_sha.eq_ignore_ascii_case(&old_sha));
    let new_sha = stage_pack(&f, op, &pack_bytes(LIVE, 4100));
    write_fresh_doc(&f, op, &new_sha, NOW);
    let (s0, w0) = (rec.signs().len(), rec.writes().len());
    assert_eq!(tick(&f.ctx).unwrap().written, 1);
    assert_eq!((rec.signs().len(), rec.writes().len()), (s0, w0 + 1), "written, nothing signed");
    assert!(gittag(&f, op).carried_pack_sha.eq_ignore_ascii_case(&new_sha));
    assert_eq!(tick(&f.ctx).unwrap().written, 0, "once");
}

/// PACK-Q4-RESEND: while an old address is kept, the pass sends the
/// update again once the last good send is 60 hours old, before its
/// document runs out at 72. Not with nothing kept, not twice, and not
/// past 72 hours.
#[test]
fn the_pass_sends_again_before_the_mirror_document_runs_out() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    let uploads = || f.mock.publish_freshness_calls.lock().unwrap().len();
    let n = uploads();
    f.now.fetch_add(61 * 3600, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n, "nothing kept: nothing sent by itself");

    keep_an_old_address(&f, op);
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1, "61 hours after the last send");
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1, "the send just made starts the clock again");
    f.now.fetch_add(59 * 3600, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1);
    f.now.fetch_add(14 * 3600, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1, "past 72 hours the card asks for a send");
}

/// R-ROT-7D: a raise of the sequence counter to the helper's answer that
/// fails is said on the report, never dropped.
#[test]
fn a_sequence_raise_that_fails_is_on_the_report() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(!r.sequence_not_kept);
    // The raise after the call writes the value the record before it
    // wrote: refuse exactly that one.
    f.ctx.db.with_conn(|c| {
        c.execute_batch(
            "CREATE TRIGGER seq_stuck BEFORE UPDATE OF freshness_last_sequence ON operators \
             WHEN new.freshness_last_sequence = old.freshness_last_sequence BEGIN SELECT RAISE(ABORT, 'no'); END;",
        )
        .unwrap()
    });
    f.now.fetch_add(60, Ordering::SeqCst);
    let r = crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(r.sequence_not_kept);
    assert_eq!(r.succeeded, 2, "the upload itself went through");
}

/// F6: «Google is the only update address.» is not said while a GitHub
/// or DNS note carries the update too. The floor still reads the mirrors
/// alone.
#[test]
fn a_ready_note_switch_is_reported_beside_the_google_channel() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    google_only(&f, op);
    let st = crate::freshness::status(&f.ctx, op).unwrap();
    assert!(st.google_only && !st.notes_ready);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    let st = crate::freshness::status(&f.ctx, op).unwrap();
    assert!(st.notes_ready);
    assert!(st.google_only);
    assert_eq!((st.distinct_providers, st.min_mirrors), (1, 1));
}

// ------------------------------------------------------------ wave 7 (L4) review

/// Each mirror row's last upload: (went through, when).
fn uploads_of(f: &Fx, op: i64) -> Vec<(bool, i64)> {
    f.ctx
        .db
        .list_freshness_endpoints(op)
        .unwrap()
        .iter()
        .map(|e| (e.last_publish_ok, e.last_publish_at_unix))
        .collect()
}

/// PACK-Q4-RESEND review: a resend that fails (the laptop is offline at
/// the 61-hour pass) leaves the good upload as it was, so the kept card
/// reads the same until 72 hours. The next pass does not send again at
/// once; one a while later does. A send someone presses still records
/// what it meets.
#[test]
fn a_failed_resend_keeps_the_good_upload_and_is_tried_again_later() {
    let f = fx();
    let _rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    keep_an_old_address(&f, op);
    let good = uploads_of(&f, op);
    assert_eq!(good, vec![(true, NOW), (true, NOW)]);
    let card = |f: &Fx| {
        crate::commands::kept_address_summaries(&f.ctx, op)
            .unwrap()
            .iter()
            .map(|k| (k.safe_to_release, k.wait_on.clone()))
            .collect::<Vec<_>>()
    };
    f.now.fetch_add(61 * 3600, Ordering::SeqCst);
    let card_before = card(&f);
    let uploads = || f.mock.publish_freshness_calls.lock().unwrap().len();
    let n = uploads();

    *f.mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: offline".into()));
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1, "sent again at 61 hours");
    assert_eq!(uploads_of(&f, op), good, "the failure does not replace the good upload");
    assert_eq!(card(&f), card_before, "the card reads the same");
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 1, "not on every pass");

    f.now.fetch_add(RETRY_AFTER_SECONDS, Ordering::SeqCst);
    *f.mock.publish_freshness_error.lock().unwrap() = None;
    tick(&f.ctx).unwrap();
    assert_eq!(uploads(), n + 2, "tried again a while later");
    let at = NOW + 61 * 3600 + RETRY_AFTER_SECONDS;
    assert_eq!(uploads_of(&f, op), vec![(true, at), (true, at)]);

    // Pressed by hand, a failure is recorded as it is.
    f.now.fetch_add(60, Ordering::SeqCst);
    *f.mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: offline".into()));
    let _ = crate::freshness::publish(&f.ctx, op, &mut |_| {});
    assert!(uploads_of(&f, op).iter().all(|(ok, t)| !ok && *t == at + 60));
}

/// LAD-5 review: a re-sign of a document that still lives, which fails,
/// is tried again hours later, not every 10 minutes (each try spends a
/// number and uploads to every mirror).
#[test]
fn a_failed_resign_of_a_usable_document_waits_hours() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    let n = rec.signs().len();
    f.now.fetch_add(25 * 3600, Ordering::SeqCst);
    rec.set(Sign::Fail(1, "io"));
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1, "a day old: tried");
    assert!(has_usable_note_document(&f.ctx, op));
    assert_eq!(gittag(&f, op).doc_try_at_unix, NOW + 25 * 3600);
    for _ in 0..3 {
        f.now.fetch_add(RETRY_AFTER_SECONDS * 2, Ordering::SeqCst);
        tick(&f.ctx).unwrap();
    }
    assert_eq!(rec.signs().len(), n + 1, "the document still lives: not every 10 minutes");
    f.now.fetch_add(AGED_RETRY_SECONDS, Ordering::SeqCst);
    rec.set(Sign::Ok);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 2);
    assert_eq!(gittag(&f, op).sign_code, "");
}

/// LAD-5 review: an event that stops before signing (here the signing
/// key cannot be read) still counts as a try, so it is not run again on
/// every pass.
#[test]
fn an_event_that_stops_before_signing_is_not_run_on_every_pass() {
    let f = fx();
    let rec = recording(&f);
    let (op, _) = relay_on(&f);
    std::fs::remove_file(crate::freshness::note_document_path(&f.ctx, op)).unwrap();
    let alias = f.ctx.db.get(op).unwrap().publisher_priv_keystore_alias;
    f.ctx.custody.forget(&alias).unwrap();
    let (n, seq) = (rec.signs().len(), last_sequence(&f, op));
    f.now.fetch_add(60, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    let t1 = NOW + 60;
    assert_eq!(gittag(&f, op).doc_try_at_unix, t1, "the try is kept");
    assert_eq!((rec.signs().len(), last_sequence(&f, op)), (n, seq), "nothing signed");
    f.now.fetch_add(60, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(gittag(&f, op).doc_try_at_unix, t1, "not run again a minute later");
    f.now.fetch_add(RETRY_AFTER_SECONDS, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(gittag(&f, op).doc_try_at_unix, t1 + 60 + RETRY_AFTER_SECONDS, "a while later it is");
}

/// PUB-5 review: the app checks the file against the pack before the
/// helper reads it, so a `pack_mismatch` for the same pack is a file
/// that changed during the read. That passes: tried again once a day, so
/// the document is not left to expire.
#[test]
fn a_pack_mismatch_for_the_same_pack_is_tried_again_once_a_day() {
    let f = fx();
    let rec = recording(&f);
    rec.set(Sign::Fail(4, "pack_mismatch"));
    let (op, _) = relay_on(&f);
    let n = rec.signs().len();
    f.now.fetch_add(RETRY_AFTER_SECONDS * 2, Ordering::SeqCst);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n, "not every 10 minutes");
    f.now.fetch_add(STUCK_RETRY_SECONDS, Ordering::SeqCst);
    rec.set(Sign::Ok);
    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), n + 1, "once a day");
    let d = gittag(&f, op);
    assert_eq!((d.sign_code.as_str(), d.sign_failed_with.as_str()), ("", ""));
}

/// F6 review: only a GitHub note whose last write carried a document for
/// the current pack makes the Google channel less alone. A DNS note
/// carries no document, and a note sent as filler carries none either.
#[test]
fn a_note_that_carries_no_document_leaves_google_alone() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    google_only(&f, op);
    addons::insert(
        &f.ctx,
        &NewAddon {
            operator_id: op,
            kind: Some(AddonKind::Dnsnote),
            state: Some(AddonState::Ready),
            ..Default::default()
        },
    )
    .unwrap();
    assert!(!crate::freshness::status(&f.ctx, op).unwrap().notes_ready, "a DNS note");

    rec.set(Sign::TooOld);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    assert!(!gittag(&f, op).carried_document);
    assert!(!crate::freshness::status(&f.ctx, op).unwrap().notes_ready, "a filler note");

    // Another pack signed since the note carried one: not this update.
    rec.set(Sign::Ok);
    crate::freshness::publish(&f.ctx, op, &mut |_| {}).unwrap();
    assert!(crate::freshness::status(&f.ctx, op).unwrap().notes_ready);
    stage_pack(&f, op, &pack_bytes(LIVE, 4100));
    assert!(!crate::freshness::status(&f.ctx, op).unwrap().notes_ready, "a note for another pack");
}

/// A key store that says it is locked, over a working one.
struct LockedCustody(Arc<dyn crate::device_custody::DeviceCustody>);

impl crate::device_custody::DeviceCustody for LockedCustody {
    fn level(&self) -> crate::device_custody::CustodyLevel {
        self.0.level()
    }
    fn is_unlocked(&self) -> bool {
        false
    }
    fn unlock(&self, _p: Option<&str>) -> crate::device_custody::Result<()> {
        Ok(())
    }
    fn lock(&self) {}
    fn put(&self, alias: &str, secret: &[u8]) -> crate::device_custody::Result<()> {
        self.0.put(alias, secret)
    }
    fn get(&self, alias: &str) -> crate::device_custody::Result<Vec<u8>> {
        self.0.get(alias)
    }
    fn forget(&self, alias: &str) -> crate::device_custody::Result<()> {
        self.0.forget(alias)
    }
    fn forget_prefix(&self, prefix: &str) -> crate::device_custody::Result<usize> {
        self.0.forget_prefix(prefix)
    }
}

/// NOTE-3 review: with the key store locked (a session passphrase, and
/// the app came back to the front) the pass runs nothing: no event, no
/// note write, no row marked failed. Once unlocked it runs.
#[test]
fn the_pass_runs_nothing_while_the_key_store_is_locked() {
    let f = fx();
    let rec = recording(&f);
    let op = relay(&f);
    stage_pack(&f, op, &pack_bytes(LIVE, 100));
    two_mirrors(&f, op);
    connect_github(&f);
    gittag_on(&f.ctx, NotesOnInput { operator_id: op }, &mut noop()).unwrap();
    // Everything due: a new epoch, a day-old document.
    f.now.fetch_add(EPOCH_SECONDS + 25 * 3600, Ordering::SeqCst);
    let (s0, w0, eps, d0) = (rec.signs().len(), rec.writes().len(), uploads_of(&f, op), gittag(&f, op));
    let uploads = f.mock.publish_freshness_calls.lock().unwrap().len();
    let mut locked = f.ctx.clone();
    locked.custody = Arc::new(LockedCustody(f.ctx.custody.clone()));
    let e = tick(&locked).unwrap_err();
    assert!(e.to_string().starts_with(crate::commands::E_CUSTODY_LOCKED), "{e}");
    assert_eq!((rec.signs().len(), rec.writes().len()), (s0, w0));
    assert_eq!(f.mock.publish_freshness_calls.lock().unwrap().len(), uploads);
    assert_eq!((uploads_of(&f, op), gittag(&f, op)), (eps, d0));

    tick(&f.ctx).unwrap();
    assert_eq!(rec.signs().len(), s0 + 1, "unlocked: the pass runs");
}
