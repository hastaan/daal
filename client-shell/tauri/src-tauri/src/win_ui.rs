//! The few Win32 calls the Windows shell makes itself, where Tauri has no
//! door: the tray menu right to left in Persian, the first-close message
//! with Daal's icon over Daal's window, and the tray icon size the system
//! asks for (desktop packaging spec D17, D19; Windows VM, 2026-12-17).
//!
//! Hand declarations, as `daal-desktop-core/src/sysproxy/windows.rs`
//! does: no new dependency.

#![cfg(windows)]

use std::ffi::c_void;

#[repr(C)]
#[allow(non_snake_case)]
struct MENUITEMINFOW {
    cbSize: u32,
    fMask: u32,
    fType: u32,
    fState: u32,
    wID: u32,
    hSubMenu: *mut c_void,
    hbmpChecked: *mut c_void,
    hbmpUnchecked: *mut c_void,
    dwItemData: usize,
    dwTypeData: *mut u16,
    cch: u32,
    hbmpItem: *mut c_void,
}

#[repr(C)]
#[allow(non_snake_case)]
struct MSGBOXPARAMSW {
    cbSize: u32,
    hwndOwner: *mut c_void,
    hInstance: *mut c_void,
    lpszText: *const u16,
    lpszCaption: *const u16,
    dwStyle: u32,
    lpszIcon: *const u16,
    dwContextHelpId: usize,
    lpfnMsgBoxCallback: *mut c_void,
    dwLanguageId: u32,
}

const MIIM_FTYPE: u32 = 0x0000_0100;
const MFT_RIGHTJUSTIFY: u32 = 0x0000_4000;
const MFT_RIGHTORDER: u32 = 0x0000_2000;

const MB_OK: u32 = 0x0000_0000;
const MB_USERICON: u32 = 0x0000_0080;
const MB_SETFOREGROUND: u32 = 0x0001_0000;
const MB_RIGHT: u32 = 0x0008_0000;
const MB_RTLREADING: u32 = 0x0010_0000;

const SM_CXSMICON: i32 = 49;

/// The icon tauri-build puts into the exe (`set_icon_with_id(…, "32512")`,
/// the IDI_APPLICATION number): Daal's own icon.
const APP_ICON_ID: usize = 32512;

#[link(name = "user32")]
extern "system" {
    fn GetMenuItemCount(menu: *mut c_void) -> i32;
    fn GetMenuItemInfoW(menu: *mut c_void, item: u32, by_position: i32, info: *mut MENUITEMINFOW) -> i32;
    fn SetMenuItemInfoW(menu: *mut c_void, item: u32, by_position: i32, info: *const MENUITEMINFOW) -> i32;
    fn MessageBoxIndirectW(params: *const MSGBOXPARAMSW) -> i32;
    fn GetSystemMetrics(index: i32) -> i32;
}

#[link(name = "kernel32")]
extern "system" {
    fn GetModuleHandleW(name: *const u16) -> *mut c_void;
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

/// Lays a popup menu out right to left (Persian) or left to right. The
/// flags are the ones Windows Forms sets for a right-to-left context menu
/// (`MFT_RIGHTORDER | MFT_RIGHTJUSTIFY` on every item); they stay when
/// muda changes an item's text later (it sets only the string).
pub fn menu_right_to_left(hmenu: isize, rtl: bool) {
    let menu = hmenu as *mut c_void;
    if menu.is_null() {
        return;
    }
    // SAFETY: `menu` is the live HMENU of the tray's menu (muda keeps it
    // for as long as the menu exists, and the tray holds the menu). The
    // structs are zeroed and sized as the API requires; only the type
    // flags are read and written back.
    unsafe {
        let n = GetMenuItemCount(menu);
        for i in 0..n.max(0) as u32 {
            let mut info: MENUITEMINFOW = std::mem::zeroed();
            info.cbSize = std::mem::size_of::<MENUITEMINFOW>() as u32;
            info.fMask = MIIM_FTYPE;
            if GetMenuItemInfoW(menu, i, 1, &mut info) == 0 {
                continue;
            }
            let flags = MFT_RIGHTORDER | MFT_RIGHTJUSTIFY;
            let want = if rtl { info.fType | flags } else { info.fType & !flags };
            if want != info.fType {
                info.fType = want;
                info.fMask = MIIM_FTYPE;
                SetMenuItemInfoW(menu, i, 1, &info);
            }
        }
    }
}

/// A one-button message with Daal's icon, owned by `owner` (Daal's
/// window, so it sits over it and has no taskbar button of its own),
/// right to left for Persian. Blocks until the person closes it: call it
/// off the main thread.
pub fn message(owner: Option<isize>, title: &str, text: &str, rtl: bool) {
    let (title, text) = (wide(title), wide(text));
    let mut style = MB_OK | MB_USERICON | MB_SETFOREGROUND;
    if rtl {
        style |= MB_RIGHT | MB_RTLREADING;
    }
    // SAFETY: the strings live until the call returns; the module handle
    // of the running exe needs no release; the icon is a resource number
    // (MAKEINTRESOURCE), not a pointer that is read.
    unsafe {
        let params = MSGBOXPARAMSW {
            cbSize: std::mem::size_of::<MSGBOXPARAMSW>() as u32,
            hwndOwner: owner.unwrap_or(0) as *mut c_void,
            hInstance: GetModuleHandleW(std::ptr::null()),
            lpszText: text.as_ptr(),
            lpszCaption: title.as_ptr(),
            dwStyle: style,
            lpszIcon: APP_ICON_ID as *const u16,
            dwContextHelpId: 0,
            lpfnMsgBoxCallback: std::ptr::null_mut(),
            dwLanguageId: 0,
        };
        MessageBoxIndirectW(&params);
    }
}

/// The width the system wants a small icon (the tray's) to be: 16 at
/// 100 %, 20 at 125 %, 24 at 150 %, 32 at 200 %.
pub fn small_icon_px() -> u32 {
    // SAFETY: a plain query with no pointers.
    let n = unsafe { GetSystemMetrics(SM_CXSMICON) };
    if n > 0 {
        n as u32
    } else {
        16
    }
}
