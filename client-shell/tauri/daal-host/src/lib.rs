//! `daal-host`: the Tauri-free code the Daal desktop app shares with its
//! command-line tool (desktop packaging spec D6, D7, M1.3, M2.1).
//!
//! * [`instance`] — one Daal per user and state directory: a lock taken
//!   at the top of the app's start, before the system proxy's owner and
//!   the engine. A second start finds it held and hands its request to
//!   the first instead of starting a second engine on the same state.
//! * [`ipc`] — the control channel the first instance listens on and a
//!   second start (or `daal …`) talks to: a Unix socket in
//!   `$XDG_RUNTIME_DIR/daal/` checked with SO_PEERCRED, or a named pipe
//!   only this user can open on Windows. One JSON-lines protocol
//!   ([`ipc::proto`]).
//!
//! Nothing here logs a request's content: only the command's name and an
//! outcome code (cmdlog::scrub on any detail).

pub mod instance;
pub mod ipc;
