//! `daal-host`: the Tauri-free code the Daal desktop app shares with its
//! command-line tool `daal` (desktop packaging spec D6, D7, M1.3, M2.1).
//!
//! Every platform (the app on Android uses these too):
//! * [`import`] — the one import pipeline: sniff, `.sbpx` unseal, the
//!   engine's importer; staged bytes deleted when the call returns.
//! * [`custody`] — device custody with its fallbacks; the desktop
//!   keyring provider.
//! * [`wizard`] — the wizard context the pipeline and a wipe need, and
//!   the wipe's reach into the operator database when none is open.
//!
//! Desktop only:
//! * [`instance`] — one Daal per user and state directory: a lock taken
//!   at the top of a start, before the system proxy's owner and the
//!   engine. A second start hands its request to the first.
//! * [`ipc`] — the control channel the first instance listens on and a
//!   second start (or `daal …`) talks to: a Unix socket checked with
//!   SO_PEERCRED, or a named pipe only this user can open on Windows.
//!   One JSON-lines protocol ([`ipc::proto`]).
//! * [`control`] — what the channel's commands do, shared by the window
//!   app and the headless `daal run`: status, connect and the reconnect
//!   wish, import and trust.
//! * [`paths`] — the state directory and where the engine library is.
//! * [`boot`] — finishing a cut-off panic wipe at a start; the shell's
//!   entries (start at login, launchers) a wipe removes.
//!
//! Nothing here logs a request's content: only the command's name and an
//! outcome code (cmdlog::scrub on any detail).

pub mod custody;
pub mod import;
pub mod wizard;

#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod boot;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod control;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod instance;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod ipc;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod paths;
