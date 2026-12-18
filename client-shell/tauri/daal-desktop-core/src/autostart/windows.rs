//! Start at login on Windows: the per-user Run value `Daal` =
//! `"<exe>" --hidden` (D11). The name matches what the installer's
//! uninstaller already deletes (`${PRODUCTNAME}`). Task Manager's
//! "Startup apps" switch does not touch the Run value; it writes
//! `Explorer\StartupApproved\Run\Daal`, a REG_BINARY whose first byte is
//! even when allowed (0x02) and odd when turned off (0x03). Daal reads
//! it and clears it only from its own switch. The pure parts are
//! compiled and tested everywhere; the registry calls on Windows only.

use std::path::Path;

pub const RUN_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Run";
pub const APPROVED_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run";
pub const VALUE: &str = "Daal";

/// The Run command for `exe`, or None for a path that cannot be one (a
/// quote, which no Windows path has).
pub fn run_command(exe: &Path) -> Option<String> {
    let s = exe.to_str()?;
    if s.is_empty() || s.contains('"') {
        return None;
    }
    Some(format!("\"{s}\" --hidden"))
}

/// Task Manager turned it off: the StartupApproved value's first byte is
/// odd. Absent or empty is "not turned off".
pub fn approved_blocks(value: Option<&[u8]>) -> bool {
    value.and_then(|v| v.first()).is_some_and(|b| b & 1 == 1)
}

#[cfg(windows)]
pub use real::{heal, remove, set, status};

#[cfg(windows)]
mod real {
    use super::*;
    use crate::autostart::Status;
    use crate::winreg;

    pub fn status() -> Status {
        let present = matches!(winreg::get_sz(RUN_KEY, VALUE), Ok(Some(_)));
        let blocked = approved_blocks(winreg::get_binary(APPROVED_KEY, VALUE).ok().flatten().as_deref());
        Status { available: true, enabled: present && !blocked, blocked_by_os: present && blocked }
    }

    pub fn set(exe: &Path, on: bool) -> Result<(), i32> {
        if on {
            let cmd = run_command(exe).ok_or(-1)?;
            winreg::set_sz(RUN_KEY, VALUE, &cmd)?;
            winreg::delete(APPROVED_KEY, VALUE)
        } else {
            winreg::delete(RUN_KEY, VALUE)?;
            winreg::delete(APPROVED_KEY, VALUE)
        }
    }

    /// The Run value names another program path: rewrite it. Turned off
    /// in Task Manager: left as it is.
    pub fn heal(exe: &Path) -> bool {
        let Ok(Some(cur)) = winreg::get_sz(RUN_KEY, VALUE) else { return false };
        if approved_blocks(winreg::get_binary(APPROVED_KEY, VALUE).ok().flatten().as_deref()) {
            return false;
        }
        match run_command(exe) {
            Some(want) if want != cur => winreg::set_sz(RUN_KEY, VALUE, &want).is_ok(),
            _ => false,
        }
    }

    pub fn remove() -> Result<(), i32> {
        set(Path::new(""), false)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn run_command_quotes_the_path() {
        assert_eq!(
            run_command(Path::new(r"C:\Users\Ali Reza\AppData\Local\Daal\daal-desktop.exe")).as_deref(),
            Some(r#""C:\Users\Ali Reza\AppData\Local\Daal\daal-desktop.exe" --hidden"#)
        );
        assert!(run_command(Path::new("a\"b")).is_none());
    }

    #[test]
    fn startup_approved_byte() {
        assert!(!approved_blocks(None));
        assert!(!approved_blocks(Some(&[])));
        assert!(!approved_blocks(Some(&[0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0])));
        assert!(approved_blocks(Some(&[0x03, 0, 0, 0, 0x8a, 0x1b, 0x4c, 0x2d, 0x10, 0xd9, 0xdb, 0x01])));
        assert!(!approved_blocks(Some(&[0x06])));
        assert!(approved_blocks(Some(&[0x07])));
    }
}
