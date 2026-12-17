//! What the tray shows for what the engine is doing (desktop packaging
//! spec D19, M1.2). Pure: the shell builds the menu from it.
//!
//! The menu: a status line (disabled), one toggle (Connect when idle,
//! Disconnect while trying or carrying), a separator, Open, Quit. The
//! icon is "on" only while a route carries.

use crate::shell_i18n::{text, Key};
use crate::shell_prefs::Locale;
use crate::sysproxy::EngineView;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Toggle {
    Connect,
    Disconnect,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Icon {
    On,
    Off,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TrayModel {
    pub status: String,
    pub toggle: Toggle,
    pub toggle_label: String,
    pub icon: Icon,
    pub open: String,
    pub quit: String,
    /// The Windows tooltip, `Daal · <status>`.
    pub tooltip: String,
}

pub fn tray_model(view: EngineView, l: Locale) -> TrayModel {
    let (status_key, toggle, icon) = match view {
        EngineView::Carrying => (Key::Connected, Toggle::Disconnect, Icon::On),
        EngineView::Trying => (Key::Connecting, Toggle::Disconnect, Icon::Off),
        EngineView::Idle => (Key::NotConnected, Toggle::Connect, Icon::Off),
    };
    let status = text(l, status_key);
    let toggle_label = text(l, if toggle == Toggle::Connect { Key::Connect } else { Key::Disconnect });
    TrayModel {
        tooltip: format!("{} · {}", text(l, Key::AppName), status),
        status,
        toggle,
        toggle_label,
        icon,
        open: text(l, Key::Open),
        quit: text(l, Key::Quit),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn model_table() {
        let table = [
            (EngineView::Carrying, Locale::En, "Connected", Toggle::Disconnect, "Disconnect", Icon::On),
            (EngineView::Trying, Locale::En, "Connecting…", Toggle::Disconnect, "Disconnect", Icon::Off),
            (EngineView::Idle, Locale::En, "Not connected", Toggle::Connect, "Connect", Icon::Off),
            (EngineView::Carrying, Locale::Fa, "وصل است", Toggle::Disconnect, "قطع اتصال", Icon::On),
            (EngineView::Idle, Locale::Fa, "وصل نیست", Toggle::Connect, "اتصال", Icon::Off),
        ];
        for (view, l, status, toggle, label, icon) in table {
            let m = tray_model(view, l);
            assert_eq!(m.status, status, "{view:?} {l:?}");
            assert_eq!(m.toggle, toggle);
            assert_eq!(m.toggle_label, label);
            assert_eq!(m.icon, icon);
        }
        let m = tray_model(EngineView::Idle, Locale::En);
        assert_eq!(m.tooltip, "Daal · Not connected");
        assert_eq!((m.open.as_str(), m.quit.as_str()), ("Open Daal", "Quit Daal"));
        assert_eq!(tray_model(EngineView::Carrying, Locale::Fa).tooltip, "دال · وصل است");
    }
}
