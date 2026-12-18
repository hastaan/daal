//! The environment for the PC's own programs (`gsettings`, `gio`,
//! `xdg-open`, the clipboard tools) when Daal runs from its AppImage
//! (desktop packaging spec M3.5).
//!
//! The AppImage's AppRun and its gtk hook point `LD_LIBRARY_PATH`,
//! `GSETTINGS_SCHEMA_DIR`, `GIO_EXTRA_MODULES`, `PATH`, `XDG_DATA_DIRS` and
//! the GTK variables into the image, so the window app finds the libraries
//! it carries. A program of the PC started with that environment loads the
//! image's older GLib: measured on Ubuntu 26.04, the PC's `gsettings` then
//! cannot load its dconf module and falls back to a memory store, so a
//! `gsettings set` for the system proxy "succeeds" and changes nothing
//! (and a restore at login would leave a dead proxy set); `gio set`
//! fails outright. Every program Daal starts on the PC goes through
//! [`apply`], which takes the image's entries back out. Outside an
//! AppImage it changes nothing.

use std::path::Path;
use std::process::Command;

/// Lists of paths the AppImage prepends entries to.
const PATH_LISTS: [&str; 11] = [
    "LD_LIBRARY_PATH",
    "PATH",
    "XDG_DATA_DIRS",
    "XDG_CONFIG_DIRS",
    "GSETTINGS_SCHEMA_DIR",
    "GIO_EXTRA_MODULES",
    "GI_TYPELIB_PATH",
    "GTK_PATH",
    "PYTHONPATH",
    "PERLLIB",
    "QT_PLUGIN_PATH",
];

/// Single paths the gtk hook sets into the image.
const SINGLE_PATHS: [&str; 5] = [
    "GTK_DATA_PREFIX",
    "GTK_EXE_PREFIX",
    "GTK_IM_MODULE_FILE",
    "GDK_PIXBUF_MODULE_FILE",
    "GIO_MODULE_DIR",
];

/// Values the gtk hook forces for the window app (`GDK_BACKEND=x11`, an
/// Adwaita theme); a program the PC starts for the person (a browser by
/// `xdg-open`) should not inherit them.
const HOOK_FORCED: [&str; 2] = ["GDK_BACKEND", "GTK_THEME"];

/// One change to a child's environment.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Change {
    Set(&'static str, String),
    Remove(&'static str),
}

/// Is `p` the image folder or inside it? (`$APPDIR//usr/lib` counts.)
fn inside(p: &str, appdir: &str) -> bool {
    let a = appdir.trim_end_matches('/');
    !a.is_empty() && p.strip_prefix(a).is_some_and(|rest| rest.is_empty() || rest.starts_with('/'))
}

/// The changes that take the image `appdir` out of an environment read
/// through `get`. Pure.
pub fn changes(appdir: &str, get: impl Fn(&str) -> Option<String>) -> Vec<Change> {
    let mut out = Vec::new();
    if appdir.trim_end_matches('/').is_empty() || !appdir.starts_with('/') {
        return out;
    }
    for k in PATH_LISTS {
        let Some(v) = get(k) else { continue };
        let kept: Vec<&str> = v.split(':').filter(|e| !e.is_empty() && !inside(e, appdir)).collect();
        let joined = kept.join(":");
        if kept.is_empty() {
            out.push(Change::Remove(k));
        } else if joined != v {
            out.push(Change::Set(k, joined));
        }
    }
    for k in SINGLE_PATHS {
        if get(k).is_some_and(|v| inside(&v, appdir)) {
            out.push(Change::Remove(k));
        }
    }
    for k in HOOK_FORCED {
        if get(k).is_some() {
            out.push(Change::Remove(k));
        }
    }
    out
}

/// The image folder when this process runs from an AppImage: `$APPDIR`,
/// with `$APPIMAGE` set and this program inside `$APPDIR`.
pub fn appdir() -> Option<String> {
    std::env::var_os("APPIMAGE")?;
    let d = std::env::var("APPDIR").ok()?;
    let exe = std::env::current_exe().ok()?;
    let exe = exe.to_str()?;
    if inside(exe, &d) || Path::new(&d).canonicalize().ok().and_then(|c| c.to_str().map(|c| inside(exe, c))).unwrap_or(false) {
        Some(d)
    } else {
        None
    }
}

/// Give `cmd` the PC's environment back (no-op outside an AppImage).
pub fn apply(cmd: &mut Command) -> &mut Command {
    if let Some(d) = appdir() {
        for c in changes(&d, |k| std::env::var(k).ok()) {
            match c {
                Change::Set(k, v) => {
                    cmd.env(k, v);
                }
                Change::Remove(k) => {
                    cmd.env_remove(k);
                }
            }
        }
    }
    cmd
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashMap;

    const D: &str = "/tmp/.mount_DaalAb12";

    fn env(pairs: &[(&str, &str)]) -> HashMap<String, String> {
        pairs.iter().map(|(k, v)| (k.to_string(), v.to_string())).collect()
    }

    fn run(e: &HashMap<String, String>) -> Vec<Change> {
        changes(D, |k| e.get(k).cloned())
    }

    /// The environment AppRun and the gtk hook leave (as read from a
    /// running AppImage of Daal), and what a host program gets instead.
    #[test]
    fn the_image_is_taken_out_and_the_pcs_entries_kept() {
        let e = env(&[
            ("LD_LIBRARY_PATH", &format!("{D}/usr/lib/:{D}/usr/lib/i386-linux-gnu/:{D}/usr/lib/x86_64-linux-gnu/:{D}/lib/")),
            ("PATH", &format!("{D}/usr/bin/:{D}/usr/sbin/:/usr/local/bin:/usr/bin:/bin")),
            ("XDG_DATA_DIRS", &format!("{D}/usr/share/:{D}/usr/share:/usr/share:/usr/share/ubuntu:/usr/local/share")),
            ("GSETTINGS_SCHEMA_DIR", &format!("{D}/usr/share/glib-2.0/schemas/:{D}//usr/share/glib-2.0/schemas")),
            ("GIO_EXTRA_MODULES", &format!("{D}/usr/lib/x86_64-linux-gnu/gio/modules")),
            ("GTK_DATA_PREFIX", D),
            ("GTK_EXE_PREFIX", &format!("{D}//usr")),
            ("GDK_PIXBUF_MODULE_FILE", &format!("{D}//usr/lib/gdk-pixbuf-2.0/2.10.0/loaders.cache")),
            ("GDK_BACKEND", "x11"),
            ("GTK_THEME", "Adwaita:light"),
            ("HOME", "/home/u"),
            ("XDG_CONFIG_DIRS", "/etc/xdg/xdg-ubuntu:/etc/xdg"),
        ]);
        let c = run(&e);
        assert!(c.contains(&Change::Remove("LD_LIBRARY_PATH")));
        assert!(c.contains(&Change::Set("PATH", "/usr/local/bin:/usr/bin:/bin".into())));
        assert!(c.contains(&Change::Set("XDG_DATA_DIRS", "/usr/share:/usr/share/ubuntu:/usr/local/share".into())));
        assert!(c.contains(&Change::Remove("GSETTINGS_SCHEMA_DIR")));
        assert!(c.contains(&Change::Remove("GIO_EXTRA_MODULES")));
        assert!(c.contains(&Change::Remove("GTK_DATA_PREFIX")));
        assert!(c.contains(&Change::Remove("GTK_EXE_PREFIX")));
        assert!(c.contains(&Change::Remove("GDK_PIXBUF_MODULE_FILE")));
        assert!(c.contains(&Change::Remove("GDK_BACKEND")));
        assert!(c.contains(&Change::Remove("GTK_THEME")));
        // Untouched: not the image's.
        assert!(!c.iter().any(|x| matches!(x, Change::Set("XDG_CONFIG_DIRS", _) | Change::Remove("XDG_CONFIG_DIRS"))));
        assert!(!c.iter().any(|x| matches!(x, Change::Set("HOME", _) | Change::Remove("HOME"))));
    }

    #[test]
    fn a_sibling_folder_with_the_same_prefix_is_not_the_image() {
        let e = env(&[("PATH", &format!("{D}-other/bin:{D}/usr/bin:/usr/bin"))]);
        assert_eq!(run(&e), vec![Change::Set("PATH", format!("{D}-other/bin:/usr/bin"))]);
    }

    #[test]
    fn nothing_changes_without_image_entries_or_with_a_bad_appdir() {
        let e = env(&[("PATH", "/usr/bin:/bin"), ("LD_LIBRARY_PATH", "/opt/lib")]);
        assert!(run(&e).is_empty());
        let poisoned = env(&[("PATH", "/usr/bin")]);
        assert!(changes("", |k| poisoned.get(k).cloned()).is_empty());
        assert!(changes("/", |k| poisoned.get(k).cloned()).is_empty());
        assert!(changes("relative/dir", |k| poisoned.get(k).cloned()).is_empty());
    }
}
