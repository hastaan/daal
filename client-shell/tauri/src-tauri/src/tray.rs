//! The tray icon (desktop packaging spec M1.2, D9, D19).
//!
//! One menu: a status line (disabled), one toggle (Connect when nothing
//! runs; Disconnect while a route is tried or carries), Open, Quit. Its
//! words come from the shared catalogs in the language the page last set
//! (`set_shell_locale`), its icon and words follow the system proxy
//! watcher's view of the engine (`refresh`, called after each 2 s tick).
//!
//! Linux: the tray is an AppIndicator. libappindicator-sys `panic!`s when
//! neither `libayatana-appindicator3.so.1` nor `libappindicator3.so.1`
//! loads, and every panic, even a caught one, runs the proxy panic hook
//! (which releases the system proxy). So the two libraries are probed
//! first, in the crate's order, and the tray is built only when one
//! loads; `catch_unwind` stays as a backstop. An AppIndicator gets no
//! click events (any click opens the menu), so Open is the way in.
//!
//! Direction: on Windows the menu is laid out right to left in Persian
//! (`win_ui::menu_right_to_left`; Tauri and muda have no setting for it).
//! On Linux the panel (GNOME Shell's AppIndicator extension, KDE's
//! system tray) draws the menu from a D-Bus description that carries no
//! direction, in the desktop's own language: nothing the app can set.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Mutex, OnceLock};

use daal_desktop_core::shell_prefs::Locale;
use daal_desktop_core::shell_tray::{self, tray_model, Icon, Toggle, TrayModel};
use daal_desktop_core::sysproxy::EngineView;
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{TrayIcon, TrayIconBuilder};
use tauri::AppHandle;

use crate::shell;

pub const TRAY_ID: &str = "daal";

/// A tray icon was built (feeds `close_action`).
static TRAY_OK: AtomicBool = AtomicBool::new(false);

pub fn tray_ok() -> bool {
    TRAY_OK.load(Ordering::SeqCst)
}

struct Items {
    tray: TrayIcon,
    menu: Menu<tauri::Wry>,
    status: MenuItem<tauri::Wry>,
    toggle: MenuItem<tauri::Wry>,
    open: MenuItem<tauri::Wry>,
    quit: MenuItem<tauri::Wry>,
}

static ITEMS: OnceLock<Items> = OnceLock::new();

/// What the tray shows now: the view and language it was drawn for.
static SHOWN: Mutex<Option<(EngineView, Locale)>> = Mutex::new(None);

/// The toggle's current meaning, for a click.
static TOGGLE: Mutex<Toggle> = Mutex::new(Toggle::Connect);

/// The tray icons at every drawn size (`tools/gen-tray-icons.py`, D19):
/// the teal tile while a route carries, a grey tile otherwise.
const ICONS: [(u32, &[u8], &[u8]); 5] = [
    (16, include_bytes!("../icons/tray-on-16.png"), include_bytes!("../icons/tray-off-16.png")),
    (20, include_bytes!("../icons/tray-on-20.png"), include_bytes!("../icons/tray-off-20.png")),
    (24, include_bytes!("../icons/tray-on-24.png"), include_bytes!("../icons/tray-off-24.png")),
    (32, include_bytes!("../icons/tray-on-32.png"), include_bytes!("../icons/tray-off-32.png")),
    (48, include_bytes!("../icons/tray-on-48.png"), include_bytes!("../icons/tray-off-48.png")),
];

/// The size this desktop's tray wants: Windows says (the small-icon
/// width, which follows the display scale); Linux panels scale a 32 px
/// image to their height (M1.2).
fn icon_px() -> u32 {
    #[cfg(windows)]
    {
        shell_tray::icon_size_for(crate::win_ui::small_icon_px())
    }
    #[cfg(not(windows))]
    {
        shell_tray::LINUX_ICON_SIZE
    }
}

fn icon(i: Icon) -> Option<tauri::image::Image<'static>> {
    let px = icon_px();
    let (_, on, off) = ICONS.iter().find(|(s, _, _)| *s == px).unwrap_or(&ICONS[0]);
    tauri::image::Image::from_bytes(if i == Icon::On { on } else { off }).ok()
}

/// Windows: the menu right to left in Persian (the VM showed it left
/// aligned). Linux: the panel draws the menu from its own language.
fn lay_out(menu: &Menu<tauri::Wry>, locale: Locale) {
    #[cfg(windows)]
    {
        use tauri::menu::ContextMenu;
        match menu.hpopupmenu() {
            Ok(h) => crate::win_ui::menu_right_to_left(h, locale == Locale::Fa),
            Err(e) => log::warn!("tray: menu direction not set: {e}"),
        }
    }
    #[cfg(not(windows))]
    let _ = (menu, locale);
}

/// Linux: can an AppIndicator library be loaded? The same two names, in
/// the same order, as libappindicator-sys.
#[cfg(target_os = "linux")]
fn indicator_library_present() -> bool {
    ["libayatana-appindicator3.so.1", "libappindicator3.so.1"].iter().any(|name| {
        // SAFETY: loading a system library runs its initialisers; it is
        // the library the tray would load next anyway. It is unloaded
        // again when the handle drops (the tray keeps its own).
        unsafe { libloading::Library::new(name) }.is_ok()
    })
}

#[cfg(not(target_os = "linux"))]
fn indicator_library_present() -> bool {
    true
}

/// Build the tray. False when there is none (no AppIndicator library, or
/// the build failed): Close then minimizes (D9).
pub fn build(app: &AppHandle, view: EngineView, locale: Locale) -> bool {
    if !indicator_library_present() {
        log::warn!("tray: no AppIndicator library; Close will minimize");
        return false;
    }
    let built = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| build_inner(app, view, locale)));
    match built {
        Ok(Ok(())) => {
            TRAY_OK.store(true, Ordering::SeqCst);
            true
        }
        Ok(Err(e)) => {
            log::warn!("tray: not built: {e}");
            false
        }
        Err(_) => {
            log::warn!("tray: not built (the tray library failed)");
            false
        }
    }
}

fn build_inner(app: &AppHandle, view: EngineView, locale: Locale) -> tauri::Result<()> {
    let m = tray_model(view, locale);
    let status = MenuItem::with_id(app, "tray.status", &m.status, false, None::<&str>)?;
    let toggle = MenuItem::with_id(app, "tray.toggle", &m.toggle_label, true, None::<&str>)?;
    let open = MenuItem::with_id(app, "tray.open", &m.open, true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "tray.quit", &m.quit, true, None::<&str>)?;
    let sep = PredefinedMenuItem::separator(app)?;
    let menu = Menu::with_items(app, &[&status, &toggle, &sep, &open, &quit])?;
    let mut b = TrayIconBuilder::with_id(TRAY_ID)
        .menu(&menu)
        .show_menu_on_left_click(false)
        .tooltip(&m.tooltip)
        .on_menu_event(|handle, event| on_menu(handle, event.id.as_ref()))
        .on_tray_icon_event(|tray, event| {
            // Windows: a left click opens the window (Linux has none).
            if let tauri::tray::TrayIconEvent::Click {
                button: tauri::tray::MouseButton::Left,
                button_state: tauri::tray::MouseButtonState::Up,
                ..
            } = event
            {
                shell::show_window_later(tray.app_handle(), None);
            }
        });
    if let Some(i) = icon(m.icon) {
        b = b.icon(i);
    } else if let Some(i) = app.default_window_icon().cloned() {
        b = b.icon(i);
    }
    let tray = b.build(app)?;
    lay_out(&menu, locale);
    *TOGGLE.lock().unwrap_or_else(|p| p.into_inner()) = m.toggle;
    *SHOWN.lock().unwrap_or_else(|p| p.into_inner()) = Some((view, locale));
    let _ = ITEMS.set(Items { tray, menu, status, toggle, open, quit });
    Ok(())
}

fn on_menu(app: &AppHandle, id: &str) {
    match id {
        "tray.toggle" => {
            let t = *TOGGLE.lock().unwrap_or_else(|p| p.into_inner());
            let h = app.clone();
            // Off the GTK / Win32 thread: a connect blocks for its check,
            // a disconnect puts the system proxy back first.
            tauri::async_runtime::spawn_blocking(move || match t {
                Toggle::Connect => shell::tray_connect(&h),
                Toggle::Disconnect => shell::person_disconnect_now(&h),
            });
        }
        "tray.open" => shell::show_window_later(app, None),
        "tray.quit" => shell::quit_from_tray(app),
        _ => {}
    }
}

fn apply(items: &Items, m: &TrayModel) {
    let _ = items.status.set_text(&m.status);
    let _ = items.toggle.set_text(&m.toggle_label);
    let _ = items.open.set_text(&m.open);
    let _ = items.quit.set_text(&m.quit);
    let _ = items.tray.set_tooltip(Some(&m.tooltip));
    if let Some(i) = icon(m.icon) {
        let _ = items.tray.set_icon(Some(i));
    }
}

/// Redraw when the view or the language changed since the last draw.
/// Returns whether the view changed (the page is told then).
pub fn refresh(view: EngineView, locale: Locale) -> bool {
    let mut shown = SHOWN.lock().unwrap_or_else(|p| p.into_inner());
    let before = *shown;
    if before == Some((view, locale)) {
        return false;
    }
    *shown = Some((view, locale));
    drop(shown);
    if let Some(items) = ITEMS.get() {
        let m = tray_model(view, locale);
        *TOGGLE.lock().unwrap_or_else(|p| p.into_inner()) = m.toggle;
        apply(items, &m);
        if before.map(|(_, l)| l) != Some(locale) {
            lay_out(&items.menu, locale);
        }
    }
    before.map(|(v, _)| v) != Some(view)
}

/// The language changed: redraw with the last view.
pub fn relabel(locale: Locale) {
    let view = SHOWN.lock().unwrap_or_else(|p| p.into_inner()).map(|(v, _)| v);
    if let Some(v) = view {
        refresh(v, locale);
    }
}
