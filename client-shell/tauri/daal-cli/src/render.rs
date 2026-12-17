//! Human lines: one status line, one line per route.

use serde_json::Value;

use crate::i18n::{t, Locale};

/// `status`: the connection in the page's words, and the local proxy
/// address (only ever loopback) once it carries.
pub fn status_line(l: Locale, v: &Value) -> String {
    if v["engine_ready"] == false {
        return t(l, "cli.engine_off");
    }
    let state = match v["state"].as_str() {
        Some("carrying") => t(l, "connection.connected"),
        Some("trying") => t(l, "conn.connecting"),
        _ => t(l, "connection.disconnected"),
    };
    let listen = v["proxy"]["listen"].as_str().unwrap_or("");
    if v["state"] == "carrying" && !listen.is_empty() {
        format!("{state} · {listen}")
    } else {
        state
    }
}

/// `routes`: the id, then the names the sender gave.
pub fn route_lines(v: &Value) -> Vec<String> {
    let Some(rows) = v["routes"].as_array() else { return vec![] };
    rows.iter()
        .map(|r| {
            let s = |k: &str| r[k].as_str().unwrap_or("").to_string();
            let names: Vec<String> = [s("publisher_name"), s("route_nickname")].into_iter().filter(|x| !x.is_empty()).collect();
            let mut line = s("route_id");
            if !names.is_empty() {
                line.push_str("  ");
                line.push_str(&names.join(" · "));
            }
            if !s("family").is_empty() {
                line.push_str("  ");
                line.push_str(&s("family"));
            }
            line
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn status_lines_in_both_languages() {
        let on = json!({"state":"carrying","engine_ready":true,"proxy":{"listen":"127.0.0.1:8080"}});
        assert_eq!(status_line(Locale::En, &on), "Connected · 127.0.0.1:8080");
        assert_eq!(status_line(Locale::Fa, &on), format!("{} · 127.0.0.1:8080", t(Locale::Fa, "connection.connected")));
        let off = json!({"state":"idle","engine_ready":true,"proxy":{"listen":"127.0.0.1:8080"}});
        assert_eq!(status_line(Locale::En, &off), "Not connected");
        assert_ne!(status_line(Locale::Fa, &off), "Not connected");
        assert_eq!(status_line(Locale::En, &json!({"state":"trying","engine_ready":true})), t(Locale::En, "conn.connecting"));
        assert_eq!(status_line(Locale::En, &json!({"state":"idle","engine_ready":false})), t(Locale::En, "cli.engine_off"));
    }

    #[test]
    fn route_lines_name_routes_only() {
        let v = json!({"routes":[{"route_id":"r1","publisher_name":"Pars","route_nickname":"A","family":"naive"},{"route_id":"r2"}]});
        assert_eq!(route_lines(&v), vec!["r1  Pars · A  naive".to_string(), "r2".to_string()]);
    }
}
