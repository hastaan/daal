//! The wizard context (operator database, keystore, staging, custody) as
//! the app and `daal run` build it, and the part of a panic wipe that
//! reaches into the operator database when none is open (desktop
//! packaging spec M2.1, moved from the app's `lib.rs`).

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{SystemTime, UNIX_EPOCH};

use daal_wizard::cli_bridge::SubprocessRunner;
use daal_wizard::commands::WizardCtx;
use daal_wizard::device_custody::DeviceCustody;
use daal_wizard::keystore::Keystore;
use daal_wizard::operator_db::OperatorDb;

/// Assemble the context. `staging_dir`, `keystore`, `deploy_bin` and
/// `custody` differ by platform and build, so the caller picks them.
pub fn ctx(
    state_dir: &Path,
    staging_dir: PathBuf,
    keystore: Arc<Keystore>,
    deploy_bin: Option<PathBuf>,
    custody: Arc<dyn DeviceCustody>,
) -> Result<WizardCtx, String> {
    let db = Arc::new(OperatorDb::open_at(state_dir.join("wizard.db")).map_err(|e| e.to_string())?);
    match db.repair_moved_paths(&staging_dir) {
        Ok(0) => {}
        Ok(n) => log::warn!("{n} stored file paths pointed at an old place and now point into the staging folder"),
        Err(e) => log::warn!("could not check stored file paths: {e}"),
    }
    let clock: Arc<dyn Fn() -> i64 + Send + Sync> =
        Arc::new(|| SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs() as i64).unwrap_or(0));
    Ok(WizardCtx {
        db,
        keystore,
        staging_dir,
        // Durable app-private storage next to wizard.db, NOT the swept
        // staging dir: a setup's journal has to survive the app being
        // killed and the machine rebooting (provision_journal).
        journal_dir: state_dir.join("provision-journal"),
        cli: Arc::new(SubprocessRunner::new(deploy_bin)),
        clock,
        custody,
    })
}

/// `daal-deploy` beside this program, if it is there (desktop). None:
/// the runner looks it up on PATH.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn deploy_beside_exe() -> Option<PathBuf> {
    let exe = std::env::current_exe().ok()?;
    let p = exe.parent()?.join(if cfg!(windows) { "daal-deploy.exe" } else { "daal-deploy" });
    p.exists().then_some(p)
}

/// The desktop context: the OS keystore, the staging folder under the
/// config directory, the keyring custody. The keyring is asked for its
/// key here, so call it only when the context is needed (`daal run`
/// builds it at the first `.sbpx`).
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn desktop_ctx(state_dir: &Path) -> Result<WizardCtx, String> {
    ctx(
        state_dir,
        daal_wizard::staging::default_staging_dir(),
        Arc::new(Keystore::new_os(state_dir)),
        deploy_beside_exe(),
        crate::custody::build_desktop(state_dir),
    )
}

/// A panic wipe's secrets step when the operator database is not open
/// (it failed at start, or the wipe is being finished at a start): the
/// keystore aliases the database file names are forgotten, and on
/// desktop the device key's keyring entry and the staging folder
/// (outside the state directory) go.
pub fn forget_secrets_without_db(state_dir: &Path) {
    let db_path = state_dir.join("wizard.db");
    if db_path.is_file() {
        if let Ok(db) = OperatorDb::open_at(&db_path) {
            let keystore = Keystore::new_os(state_dir);
            for a in db.list_all_keystore_aliases().unwrap_or_default() {
                let _ = keystore.forget(&a);
            }
        }
    }
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    crate::custody::forget_desktop_dwk();
    #[cfg(not(target_os = "android"))]
    {
        let staging = daal_wizard::staging::default_staging_dir();
        if staging.exists() {
            let _ = std::fs::remove_dir_all(&staging);
        }
    }
}
