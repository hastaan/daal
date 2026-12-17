//! The few HKCU registry calls the desktop shell makes (autostart's Run
//! and StartupApproved values). Hand declarations, as in
//! `sysproxy/windows.rs`: their layout is the one written here and does
//! not move with a crate version. Windows only.

#![allow(unsafe_code)]

use std::ffi::c_void;

const REG_SZ: u32 = 1;
const ERROR_SUCCESS: i32 = 0;
const ERROR_FILE_NOT_FOUND: i32 = 2;
const ERROR_MORE_DATA: i32 = 234;
/// `RRF_RT_REG_SZ`
const RRF_RT_REG_SZ: u32 = 0x0000_0002;
/// `RRF_RT_REG_BINARY`
const RRF_RT_REG_BINARY: u32 = 0x0000_0008;

/// `HKEY_CURRENT_USER`, sign extended to the pointer's width.
fn hkcu() -> *mut c_void {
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

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

/// Write a REG_SZ value under HKCU\`key`.
pub fn set_sz(key: &str, name: &str, value: &str) -> Result<(), i32> {
    let (k, n, d) = (wide(key), wide(name), wide(value));
    // SAFETY: NUL-terminated wide strings that live across the call; the
    // length is the data's own in bytes, with its NUL.
    let rc = unsafe {
        RegSetKeyValueW(hkcu(), k.as_ptr(), n.as_ptr(), REG_SZ, d.as_ptr() as *const c_void, (d.len() * 2) as u32)
    };
    if rc == ERROR_SUCCESS {
        Ok(())
    } else {
        Err(rc)
    }
}

/// Delete a value under HKCU\`key`. Not there is fine.
pub fn delete(key: &str, name: &str) -> Result<(), i32> {
    let (k, n) = (wide(key), wide(name));
    // SAFETY: two NUL-terminated wide strings that live across the call.
    let rc = unsafe { RegDeleteKeyValueW(hkcu(), k.as_ptr(), n.as_ptr()) };
    if rc == ERROR_SUCCESS || rc == ERROR_FILE_NOT_FOUND {
        Ok(())
    } else {
        Err(rc)
    }
}

fn get_raw(key: &str, name: &str, flags: u32) -> Result<Option<Vec<u8>>, i32> {
    let (k, n) = (wide(key), wide(name));
    let mut len: u32 = 0;
    let mut kind: u32 = 0;
    // SAFETY: a size query (NULL data); the strings live across the call.
    let rc = unsafe { RegGetValueW(hkcu(), k.as_ptr(), n.as_ptr(), flags, &mut kind, std::ptr::null_mut(), &mut len) };
    if rc == ERROR_FILE_NOT_FOUND {
        return Ok(None);
    }
    if rc != ERROR_SUCCESS && rc != ERROR_MORE_DATA {
        return Err(rc);
    }
    let mut buf = vec![0u8; len as usize + 2];
    let mut len2 = buf.len() as u32;
    // SAFETY: `buf` is `len2` bytes long and lives across the call.
    let rc = unsafe {
        RegGetValueW(hkcu(), k.as_ptr(), n.as_ptr(), flags, &mut kind, buf.as_mut_ptr() as *mut c_void, &mut len2)
    };
    if rc == ERROR_FILE_NOT_FOUND {
        return Ok(None);
    }
    if rc != ERROR_SUCCESS {
        return Err(rc);
    }
    buf.truncate(len2 as usize);
    Ok(Some(buf))
}

/// A REG_SZ value under HKCU\`key`, or None when it is not there.
pub fn get_sz(key: &str, name: &str) -> Result<Option<String>, i32> {
    Ok(get_raw(key, name, RRF_RT_REG_SZ)?.map(|b| {
        let mut w: Vec<u16> = b.chunks_exact(2).map(|c| u16::from_le_bytes([c[0], c[1]])).collect();
        while w.last() == Some(&0) {
            w.pop();
        }
        String::from_utf16_lossy(&w)
    }))
}

/// A REG_BINARY value under HKCU\`key`, or None when it is not there.
pub fn get_binary(key: &str, name: &str) -> Result<Option<Vec<u8>>, i32> {
    get_raw(key, name, RRF_RT_REG_BINARY)
}
