//! `daal-desktop-core` is the Tauri-agnostic Rust core for the
//! Daal desktop GUI. It owns:
//!
//! * `engine` — the dlopen wrapper around `libdaalcore.{so,dll,dylib}`
//!   and the typed Rust API over the engine_* C ABI.
//! * `sysproxy` — desktop only: the OS system proxy pointed at the
//!   engine's loopback proxy (proxy mode), saved before, restored after,
//!   and after a crash (specs/desktop-proxy-mode-v1.md §3, §4).
//! * `tun_helper` — IPC with the privileged TUN helper (Linux) or
//!   Windows service.
//! * `commands` — the typed Tauri command surface (each command has a
//!   plain-Rust function plus an optional `#[tauri::command]` shim
//!   gated by the `tauri` feature flag in the GUI shell crate).
//! * `engine_boot` — the engine loaded and started once per process
//!   (`BootCell`), shared by the app's start and Android's VPN service.
//! * `cmdlog` — the one log line every failing command writes.
//! * `ui_life` — on Android the app outlives its screen: an activity
//!   that goes away does not end the process (the VPN service and the
//!   engine live in it), and a new one re-attaches a page.
//! * `state` — `AppState` with a mutex-protected handle to the engine.
//! * desktop shell behaviour (specs/desktop-packaging-v1.md M1):
//!   `autostart` (start at login), `connect_wish` (reconnect at start),
//!   `shell_prefs`, `shell_i18n` and `shell_tray` (the tray's words),
//!   `launcher` (Linux desktop shortcut, AppImage menu entry).
//!
//! Everything in this crate compiles without Node, Tauri, or any GUI
//! dependency, which keeps `cargo test` fast and CI simple.

#![deny(unsafe_code)]

#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod autostart;
pub mod cmdlog;
pub mod commands;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod connect_wish;
pub mod engine;
pub mod engine_boot;
pub mod errors;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod hostenv;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod launcher;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod shell_i18n;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod shell_prefs;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod shell_tray;
pub mod wipe;
#[cfg(windows)]
mod winreg;
pub mod state;
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub mod sysproxy;
pub mod tun_helper;
pub mod ui_life;

pub use crate::errors::DesktopError;
pub use crate::state::AppState;
