//! The files of the system-proxy owner, all in the state directory:
//!
//! * `sysproxy-saved.json`: the settings from before Daal changed them,
//!   written (tmp + fsync + rename) BEFORE the first write to the system,
//!   deleted once a restore has been read back. Its presence at start is
//!   the "a crash left the proxy pointing at Daal" signal.
//! * `desktop-proxy.json`: `{"port":P}`, the proxy port of this install,
//!   drawn by the engine the first time and passed back every session
//!   (§2.2).
//!
//! The state directory goes with a panic wipe, and so do both.

use std::fs;
use std::io::{self, Write};
use std::path::Path;

use serde::{Deserialize, Serialize};

use super::{Listen, Saved};

pub const MARKER_FILE: &str = "sysproxy-saved.json";
pub const PORT_FILE: &str = "desktop-proxy.json";

/// The marker's format version.
const VERSION: u32 = 1;

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Marker {
    pub v: u32,
    /// The values to put back (the backend is in its tag).
    pub saved: Saved,
    /// The address Daal wrote, `127.0.0.1:P`: a restore only overwrites
    /// a setting that still points here.
    pub our_listen: String,
    pub written_at: u64,
}

impl Marker {
    pub fn new(saved: Saved, l: Listen, now: u64) -> Marker {
        Marker { v: VERSION, saved, our_listen: l.to_string(), written_at: now }
    }
}

/// `Ok(None)`: no marker. `Err`: one that cannot be read or parsed.
pub fn read(state_dir: &Path) -> io::Result<Option<Marker>> {
    let bytes = match fs::read(state_dir.join(MARKER_FILE)) {
        Ok(b) => b,
        Err(e) if e.kind() == io::ErrorKind::NotFound => return Ok(None),
        Err(e) => return Err(e),
    };
    serde_json::from_slice(&bytes)
        .map(Some)
        .map_err(|_| io::Error::new(io::ErrorKind::InvalidData, "marker does not parse"))
}

pub fn write(state_dir: &Path, m: &Marker) -> io::Result<()> {
    fs::create_dir_all(state_dir)?;
    let body = serde_json::to_vec(m).map_err(|_| io::Error::new(io::ErrorKind::InvalidData, "marker"))?;
    write_atomic(&state_dir.join(MARKER_FILE), &body)
}

pub fn remove(state_dir: &Path) {
    let _ = fs::remove_file(state_dir.join(MARKER_FILE));
}

pub fn exists(state_dir: &Path) -> bool {
    state_dir.join(MARKER_FILE).exists()
}

/// The stored port, if any.
pub fn read_port(state_dir: &Path) -> Option<u16> {
    #[derive(Deserialize)]
    struct P {
        port: u16,
    }
    let b = fs::read(state_dir.join(PORT_FILE)).ok()?;
    let p: P = serde_json::from_slice(&b).ok()?;
    (p.port >= 1024).then_some(p.port)
}

pub fn write_port(state_dir: &Path, port: u16) -> io::Result<()> {
    fs::create_dir_all(state_dir)?;
    let body = serde_json::json!({ "port": port }).to_string();
    write_atomic(&state_dir.join(PORT_FILE), body.as_bytes())
}

/// Write `bytes` to `path` so that a crash leaves the old file or the
/// new one, never half of one: a temporary beside it, synced, renamed
/// over, and the directory synced. Owner-only on unix (the marker can
/// hold a proxy host of the person's).
pub fn write_atomic(path: &Path, bytes: &[u8]) -> io::Result<()> {
    let dir = path.parent().unwrap_or_else(|| Path::new("."));
    let name = path
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_else(|| "f".into());
    let tmp = dir.join(format!(".{name}.tmp"));
    let mut opts = fs::OpenOptions::new();
    opts.write(true).create(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.mode(0o600);
    }
    let res = (|| {
        let mut f = opts.open(&tmp)?;
        f.write_all(bytes)?;
        f.sync_all()?;
        drop(f);
        fs::rename(&tmp, path)?;
        #[cfg(unix)]
        if let Ok(d) = fs::File::open(dir) {
            let _ = d.sync_all();
        }
        Ok(())
    })();
    if res.is_err() {
        let _ = fs::remove_file(&tmp);
    }
    res
}
