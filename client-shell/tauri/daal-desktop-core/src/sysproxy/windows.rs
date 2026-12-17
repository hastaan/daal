//! Windows' system proxy: WinINet's per-connection options for the LAN
//! connection, the current user only, no admin rights (§3.1).
//!
//! `InternetSetOptionW(INTERNET_OPTION_PER_CONNECTION_OPTION)` with the
//! flags (`PROXY_TYPE_DIRECT | PROXY_TYPE_PROXY`: auto-detect and PAC off
//! while on), `http=127.0.0.1:P;https=127.0.0.1:P` (per scheme: a bare
//! `host:port` would mean every protocol) and the bypass list; then
//! `SETTINGS_CHANGED`, `PROXY_SETTINGS_CHANGED` and `REFRESH`, so running
//! programs read it again. WinINet keeps the registry values
//! (`ProxyEnable`, `ProxyServer`, `ProxyOverride`,
//! `DefaultConnectionSettings`) consistent, which direct registry writes
//! do not.
//!
//! The pure parts (the strings, the flags, the saved state) compile and
//! are tested everywhere. The calls compile on Windows only, and this
//! machine has no Windows target: they are kept small and are reviewed
//! against the Windows SDK's `wininet.h` (P2 runs them). The structures
//! are declared here, not taken from `windows-sys`, so their layout is
//! the one written below and does not move with a crate version.

#![allow(unsafe_code)]

use serde::{Deserialize, Serialize};

use super::Listen;

pub const PROXY_TYPE_DIRECT: u32 = 0x1;
pub const PROXY_TYPE_PROXY: u32 = 0x2;
pub const PROXY_TYPE_AUTO_PROXY_URL: u32 = 0x4;
pub const PROXY_TYPE_AUTO_DETECT: u32 = 0x8;

/// The flags while Daal is on: a proxy, and direct for the bypass list.
pub const FLAGS_ON: u32 = PROXY_TYPE_DIRECT | PROXY_TYPE_PROXY;

/// The per-scheme server string: HTTP and HTTPS only, never SOCKS.
pub fn server_for(l: Listen) -> String {
    format!("http={l};https={l}")
}

/// The bypass list in WinINet's form (`;`-separated, `*` wildcards,
/// `<local>` = names without a dot). The same set as `super::BYPASS`.
pub fn bypass_list() -> String {
    let mut v: Vec<String> = vec![
        "localhost".into(),
        "127.*".into(),
        "10.*".into(),
    ];
    for n in 16..=31 {
        v.push(format!("172.{n}.*"));
    }
    v.extend(["192.168.*", "169.254.*", "[::1]", "*.local", "*.ir", "<local>"].map(String::from));
    v.join(";")
}

/// What the LAN connection's options hold.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct WinSaved {
    pub flags: u32,
    pub server: String,
    pub bypass: String,
    pub autoconfig_url: String,
}

impl WinSaved {
    /// The proxy is on and one of its entries is `l`.
    pub fn points_at(&self, l: Listen) -> bool {
        if self.flags & PROXY_TYPE_PROXY == 0 {
            return false;
        }
        let want = l.to_string();
        self.server.split(';').any(|e| {
            let addr = e.rsplit('=').next().unwrap_or("").trim();
            let addr = addr.strip_prefix("http://").unwrap_or(addr);
            addr == want
        })
    }

    /// Windows' own default: direct, with automatic detection.
    pub fn direct() -> WinSaved {
        WinSaved {
            flags: PROXY_TYPE_DIRECT | PROXY_TYPE_AUTO_DETECT,
            server: String::new(),
            bypass: String::new(),
            autoconfig_url: String::new(),
        }
    }

    /// Daal's setting.
    pub fn ours(l: Listen) -> WinSaved {
        WinSaved { flags: FLAGS_ON, server: server_for(l), bypass: bypass_list(), autoconfig_url: String::new() }
    }
}

/// The restore-at-login entry on Windows (§3.4): a value under
/// `HKCU\Software\Microsoft\Windows\CurrentVersion\RunOnce`. Windows
/// sends no exit to the app when it shuts down, restarts or logs off, so
/// a PC switched off while connected would come back with every browser
/// pointing at a closed port. The value runs `--restore-proxy` at the
/// next logon of this user (Windows deletes it before it runs); it is
/// written with the marker and deleted with it.
pub const RUN_ONCE_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\RunOnce";
pub const RUN_ONCE_VALUE: &str = "DaalProxyRestore";

/// RunOnce command lines longer than this are not run.
pub const RUN_ONCE_MAX: usize = 260;

/// The RunOnce command for `exe`, or `None` when it cannot be one (too
/// long, or a path with a quote, which no Windows path has).
pub fn run_once_command(exe: &std::path::Path) -> Option<String> {
    let exe = exe.to_str()?;
    if exe.is_empty() || exe.contains('"') {
        return None;
    }
    let cmd = format!("\"{exe}\" --restore-proxy");
    (cmd.encode_utf16().count() < RUN_ONCE_MAX).then_some(cmd)
}

/// Is the RunOnce value `found` (as read; `None` = no value) the
/// command for `exe`? Anything else (gone, another program's path, an
/// older install's) is not Daal's restore entry for this program.
pub fn run_once_is_ours(found: Option<&str>, exe: &std::path::Path) -> bool {
    match (found, run_once_command(exe)) {
        (Some(f), Some(want)) => f == want,
        _ => false,
    }
}

#[cfg(windows)]
pub use ffi::{run_once_get, run_once_remove, run_once_set, WindowsBackend};

#[cfg(windows)]
mod ffi {
    use std::ffi::c_void;
    use std::ptr;

    use super::super::{Backend, BackendKind, Fail, Listen, Saved};
    use super::{WinSaved, PROXY_TYPE_DIRECT};

    // wininet.h
    const INTERNET_OPTION_REFRESH: u32 = 37;
    const INTERNET_OPTION_SETTINGS_CHANGED: u32 = 39;
    const INTERNET_OPTION_PER_CONNECTION_OPTION: u32 = 75;
    const INTERNET_OPTION_PROXY_SETTINGS_CHANGED: u32 = 95;
    const INTERNET_PER_CONN_FLAGS: u32 = 1;
    const INTERNET_PER_CONN_PROXY_SERVER: u32 = 2;
    const INTERNET_PER_CONN_PROXY_BYPASS: u32 = 3;
    const INTERNET_PER_CONN_AUTOCONFIG_URL: u32 = 4;
    /// The flags as the settings page shows them (IE 7 and later); a
    /// query falls back to `INTERNET_PER_CONN_FLAGS` where it fails.
    const INTERNET_PER_CONN_FLAGS_UI: u32 = 10;

    /// `INTERNET_PER_CONN_OPTIONW.Value`: DWORD, LPWSTR or FILETIME.
    #[repr(C)]
    #[derive(Clone, Copy)]
    union OptionValue {
        dw_value: u32,
        psz_value: *mut u16,
        ft_value: [u32; 2],
    }

    /// `INTERNET_PER_CONN_OPTIONW`.
    #[repr(C)]
    #[derive(Clone, Copy)]
    struct PerConnOption {
        dw_option: u32,
        value: OptionValue,
    }

    /// `INTERNET_PER_CONN_OPTION_LISTW`. `psz_connection` NULL = the LAN
    /// connection.
    #[repr(C)]
    struct PerConnOptionList {
        dw_size: u32,
        psz_connection: *mut u16,
        dw_option_count: u32,
        dw_option_error: u32,
        p_options: *mut PerConnOption,
    }

    #[link(name = "wininet")]
    extern "system" {
        fn InternetSetOptionW(h: *mut c_void, option: u32, buffer: *mut c_void, len: u32) -> i32;
        fn InternetQueryOptionW(h: *mut c_void, option: u32, buffer: *mut c_void, len: *mut u32) -> i32;
    }

    #[link(name = "kernel32")]
    extern "system" {
        fn GlobalFree(h: *mut c_void) -> *mut c_void;
    }

    // winreg.h / winerror.h
    const REG_SZ: u32 = 1;
    const RRF_RT_REG_SZ: u32 = 0x0000_0002;
    const ERROR_SUCCESS: i32 = 0;
    const ERROR_FILE_NOT_FOUND: i32 = 2;
    const ERROR_MORE_DATA: i32 = 234;
    const ERROR_UNSUPPORTED_TYPE: i32 = 1630;
    /// `HKEY_CURRENT_USER`: `(HKEY)(ULONG_PTR)((LONG)0x80000001)`, sign
    /// extended to the pointer's width.
    fn hkey_current_user() -> *mut c_void {
        (0x8000_0001u32 as i32) as isize as *mut c_void
    }

    #[link(name = "advapi32")]
    extern "system" {
        fn RegSetKeyValueW(
            hkey: *mut c_void,
            sub_key: *const u16,
            value_name: *const u16,
            kind: u32,
            data: *const c_void,
            len: u32,
        ) -> i32;
        fn RegDeleteKeyValueW(hkey: *mut c_void, sub_key: *const u16, value_name: *const u16) -> i32;
        fn RegGetValueW(
            hkey: *mut c_void,
            sub_key: *const u16,
            value_name: *const u16,
            flags: u32,
            kind: *mut u32,
            data: *mut c_void,
            len: *mut u32,
        ) -> i32;
    }

    /// Read the RunOnce value: `Ok(None)` when it is not there. A value
    /// of another type, or longer than any command of ours, reads as
    /// `Some("")` (not ours).
    pub fn run_once_get() -> Result<Option<String>, Fail> {
        let key = wide(super::RUN_ONCE_KEY);
        let name = wide(super::RUN_ONCE_VALUE);
        let mut buf = vec![0u16; 2 * super::RUN_ONCE_MAX];
        let mut len = (buf.len() * 2) as u32;
        // SAFETY: two NUL-terminated wide strings and a buffer of `len`
        // bytes, all live across the call; the type pointer may be NULL.
        let rc = unsafe {
            RegGetValueW(
                hkey_current_user(),
                key.as_ptr(),
                name.as_ptr(),
                RRF_RT_REG_SZ,
                ptr::null_mut(),
                buf.as_mut_ptr() as *mut c_void,
                &mut len,
            )
        };
        match rc {
            ERROR_SUCCESS => {
                let n = (len as usize / 2).min(buf.len());
                let text = buf[..n].split(|&c| c == 0).next().unwrap_or(&[]);
                Ok(Some(String::from_utf16_lossy(text)))
            }
            ERROR_FILE_NOT_FOUND => Ok(None),
            ERROR_MORE_DATA | ERROR_UNSUPPORTED_TYPE => Ok(Some(String::new())),
            _ => Err(Fail),
        }
    }

    /// Write the RunOnce value for `exe` (see [`super::RUN_ONCE_KEY`]).
    pub fn run_once_set(exe: &std::path::Path) -> Result<(), Fail> {
        let cmd = super::run_once_command(exe).ok_or(Fail)?;
        let key = wide(super::RUN_ONCE_KEY);
        let name = wide(super::RUN_ONCE_VALUE);
        let data = wide(&cmd);
        // SAFETY: three NUL-terminated wide strings that live across the
        // call; the length is the data's own, in bytes, with its NUL.
        let rc = unsafe {
            RegSetKeyValueW(
                hkey_current_user(),
                key.as_ptr(),
                name.as_ptr(),
                REG_SZ,
                data.as_ptr() as *const c_void,
                (data.len() * 2) as u32,
            )
        };
        if rc == ERROR_SUCCESS {
            Ok(())
        } else {
            Err(Fail)
        }
    }

    /// Delete the RunOnce value. Not there is fine.
    pub fn run_once_remove() -> Result<(), Fail> {
        let key = wide(super::RUN_ONCE_KEY);
        let name = wide(super::RUN_ONCE_VALUE);
        // SAFETY: two NUL-terminated wide strings that live across the call.
        let rc = unsafe { RegDeleteKeyValueW(hkey_current_user(), key.as_ptr(), name.as_ptr()) };
        if rc == ERROR_SUCCESS || rc == ERROR_FILE_NOT_FOUND {
            Ok(())
        } else {
            Err(Fail)
        }
    }

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    /// Copy a string WinINet allocated, then free it (GlobalFree, as its
    /// documentation says for queried strings).
    unsafe fn take_string(p: *mut u16) -> String {
        if p.is_null() {
            return String::new();
        }
        let mut n = 0usize;
        while *p.add(n) != 0 {
            n += 1;
        }
        let s = String::from_utf16_lossy(std::slice::from_raw_parts(p, n));
        GlobalFree(p as *mut c_void);
        s
    }

    fn query_with(flags_option: u32) -> Result<WinSaved, Fail> {
        let zero = OptionValue { ft_value: [0, 0] };
        let mut opts = [
            PerConnOption { dw_option: flags_option, value: zero },
            PerConnOption { dw_option: INTERNET_PER_CONN_PROXY_SERVER, value: zero },
            PerConnOption { dw_option: INTERNET_PER_CONN_PROXY_BYPASS, value: zero },
            PerConnOption { dw_option: INTERNET_PER_CONN_AUTOCONFIG_URL, value: zero },
        ];
        let mut list = PerConnOptionList {
            dw_size: std::mem::size_of::<PerConnOptionList>() as u32,
            psz_connection: ptr::null_mut(),
            dw_option_count: opts.len() as u32,
            dw_option_error: 0,
            p_options: opts.as_mut_ptr(),
        };
        let mut len = std::mem::size_of::<PerConnOptionList>() as u32;
        // SAFETY: `list` and `opts` live across the call; the sizes are
        // the structures' own.
        let ok = unsafe {
            InternetQueryOptionW(
                ptr::null_mut(),
                INTERNET_OPTION_PER_CONNECTION_OPTION,
                &mut list as *mut PerConnOptionList as *mut c_void,
                &mut len,
            )
        };
        if ok == 0 {
            return Err(Fail);
        }
        // SAFETY: on success WinINet filled each option's value with the
        // member its option names: a DWORD for the flags, an allocated
        // string (or NULL) for the other three, freed by take_string.
        unsafe {
            Ok(WinSaved {
                flags: opts[0].value.dw_value,
                server: take_string(opts[1].value.psz_value),
                bypass: take_string(opts[2].value.psz_value),
                autoconfig_url: take_string(opts[3].value.psz_value),
            })
        }
    }

    pub fn query() -> Result<WinSaved, Fail> {
        query_with(INTERNET_PER_CONN_FLAGS_UI).or_else(|_| query_with(INTERNET_PER_CONN_FLAGS))
    }

    pub fn set(s: &WinSaved) -> Result<(), Fail> {
        let mut server = wide(&s.server);
        let mut bypass = wide(&s.bypass);
        let mut url = wide(&s.autoconfig_url);
        let text = |v: &mut Vec<u16>, empty: bool| OptionValue {
            psz_value: if empty { ptr::null_mut() } else { v.as_mut_ptr() },
        };
        let mut opts = [
            PerConnOption { dw_option: INTERNET_PER_CONN_FLAGS, value: OptionValue { dw_value: s.flags } },
            PerConnOption {
                dw_option: INTERNET_PER_CONN_PROXY_SERVER,
                value: text(&mut server, s.server.is_empty()),
            },
            PerConnOption {
                dw_option: INTERNET_PER_CONN_PROXY_BYPASS,
                value: text(&mut bypass, s.bypass.is_empty()),
            },
            PerConnOption {
                dw_option: INTERNET_PER_CONN_AUTOCONFIG_URL,
                value: text(&mut url, s.autoconfig_url.is_empty()),
            },
        ];
        let mut list = PerConnOptionList {
            dw_size: std::mem::size_of::<PerConnOptionList>() as u32,
            psz_connection: ptr::null_mut(),
            dw_option_count: opts.len() as u32,
            dw_option_error: 0,
            p_options: opts.as_mut_ptr(),
        };
        // SAFETY: `list`, `opts` and the three wide strings they point
        // into live until after the call.
        let ok = unsafe {
            InternetSetOptionW(
                ptr::null_mut(),
                INTERNET_OPTION_PER_CONNECTION_OPTION,
                &mut list as *mut PerConnOptionList as *mut c_void,
                std::mem::size_of::<PerConnOptionList>() as u32,
            )
        };
        if ok == 0 {
            return Err(Fail);
        }
        // SAFETY: notifications with no buffer.
        unsafe {
            InternetSetOptionW(ptr::null_mut(), INTERNET_OPTION_SETTINGS_CHANGED, ptr::null_mut(), 0);
            InternetSetOptionW(ptr::null_mut(), INTERNET_OPTION_PROXY_SETTINGS_CHANGED, ptr::null_mut(), 0);
            InternetSetOptionW(ptr::null_mut(), INTERNET_OPTION_REFRESH, ptr::null_mut(), 0);
        }
        Ok(())
    }

    pub struct WindowsBackend;

    impl Backend for WindowsBackend {
        fn kind(&self) -> BackendKind {
            BackendKind::Windows
        }
        fn read(&mut self) -> Result<Saved, Fail> {
            query().map(Saved::Windows)
        }
        fn write_ours(&mut self, l: Listen) -> Result<(), Fail> {
            set(&WinSaved::ours(l))
        }
        fn write_saved(&mut self, s: &Saved) -> Result<(), Fail> {
            match s {
                Saved::Windows(w) => set(w),
                _ => Err(Fail),
            }
        }
        fn write_direct(&mut self) -> Result<(), Fail> {
            set(&WinSaved {
                flags: PROXY_TYPE_DIRECT,
                server: String::new(),
                bypass: String::new(),
                autoconfig_url: String::new(),
            })
        }
        fn direct(&self) -> Saved {
            Saved::Windows(WinSaved::direct())
        }
    }
}
