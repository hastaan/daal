//! A minimal stderr logger (desktop packaging spec M2.3 step 10): one
//! line per event, every line through `cmdlog::scrub`, no time
//! when the journal adds its own (`JOURNAL_STREAM`).

use std::io::Write;

use daal_desktop_core::cmdlog;

struct Stderr {
    level: log::LevelFilter,
    time: bool,
}

/// `HH:MM:SS` (UTC) of now.
fn clock() -> String {
    let s = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0) % 86_400;
    format!("{:02}:{:02}:{:02}", s / 3600, s / 60 % 60, s % 60)
}

/// One log line, as written.
pub fn line(level: log::Level, msg: &str, time: Option<&str>) -> String {
    // Every line, not only failures: no address or name reaches a journal.
    let msg = cmdlog::scrub(msg);
    let lvl = level.as_str().to_ascii_lowercase();
    match time {
        Some(t) => format!("{t} {lvl} {msg}"),
        None => format!("{lvl} {msg}"),
    }
}

impl log::Log for Stderr {
    fn enabled(&self, m: &log::Metadata) -> bool {
        m.level() <= self.level
    }

    fn log(&self, r: &log::Record) {
        if !self.enabled(r.metadata()) {
            return;
        }
        let t = self.time.then(clock);
        let l = line(r.level(), &r.args().to_string(), t.as_deref());
        let _ = writeln!(std::io::stderr().lock(), "{l}");
    }

    fn flush(&self) {}
}

pub fn init(level: log::LevelFilter) {
    let time = std::env::var_os("JOURNAL_STREAM").is_none();
    if log::set_logger(Box::leak(Box::new(Stderr { level, time }))).is_ok() {
        log::set_max_level(level);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn one_line_per_event_and_failures_scrubbed() {
        let l = line(log::Level::Warn, "could not reach 203.0.113.7:443\nagain", None);
        assert!(!l.contains('\n'));
        assert!(!l.contains("203.0.113.7"), "{l}");
        assert!(line(log::Level::Info, "ipc: status ok", Some("10:00:00")).starts_with("10:00:00 info "));
    }
}
