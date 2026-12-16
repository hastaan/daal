//! Process-wide app state. Holds the loaded `Engine` and the heartbeat.
//!
//! `AppState` is `Send + Sync` and meant to be shared via `Arc` across
//! Tauri command handlers and background threads.

use std::path::PathBuf;
use std::sync::Arc;

use crate::engine::{Engine, HeartbeatSupervisor};

#[derive(Clone)]
pub struct AppState {
    pub engine: Arc<Engine>,
    pub heartbeat: Arc<HeartbeatSupervisor>,
    /// Per-process state directory; passed to engine_init.
    pub state_dir: PathBuf,
}

impl AppState {
    pub fn new(engine: Arc<Engine>, state_dir: PathBuf) -> Self {
        Self {
            engine,
            heartbeat: Arc::new(HeartbeatSupervisor::new()),
            state_dir,
        }
    }
}
