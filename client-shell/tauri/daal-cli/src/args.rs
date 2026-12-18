//! The command line (desktop packaging spec M2.2), by hand: no parser
//! crate. Global flags may stand anywhere. No secret is ever an
//! argument (D29): `import` reads a file or stdin, never bytes on argv.

use std::path::PathBuf;

use daal_desktop_core::connect_wish::Way;

use crate::i18n::Locale;

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Global {
    pub json: bool,
    pub lang: Option<Locale>,
    pub no_start: bool,
}

/// Where `import` reads the file.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Source {
    Stdin,
    File(PathBuf),
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Verb {
    Help,
    Status { check: bool },
    Connect { way: Option<Way>, wait: bool, timeout_s: Option<u64> },
    Disconnect,
    Import { from: Source, trust_fingerprint: Option<String> },
    Trust { fp: String, decision: &'static str },
    Routes,
    Use { way: Way },
    Proxy { url: bool },
    Open,
    Quit,
    Run { system_proxy: bool, connect: Option<bool> },
    Version,
    RestoreProxy,
    Address,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Parsed {
    pub global: Global,
    pub verb: Verb,
}

/// A command line that is not one of ours.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Usage(pub String);

fn way_of(s: &str) -> Way {
    if s == "auto" {
        Way::Auto
    } else {
        Way::Route { route_id: s.to_string() }
    }
}

pub fn parse<I, S>(args: I) -> Result<Parsed, Usage>
where
    I: IntoIterator<Item = S>,
    S: Into<String>,
{
    let mut global = Global::default();
    let mut words: Vec<String> = Vec::new();
    let mut it = args.into_iter().map(Into::into);
    while let Some(a) = it.next() {
        match a.as_str() {
            "--json" => global.json = true,
            "--no-start" => global.no_start = true,
            "--lang" => {
                let v = it.next().ok_or_else(|| Usage("--lang needs en or fa".into()))?;
                global.lang = Some(lang(&v)?);
            }
            s if s.starts_with("--lang=") => global.lang = Some(lang(&s["--lang=".len()..])?),
            _ => words.push(a),
        }
    }
    let verb = verb(&words)?;
    Ok(Parsed { global, verb })
}

fn lang(v: &str) -> Result<Locale, Usage> {
    match v {
        "en" => Ok(Locale::En),
        "fa" => Ok(Locale::Fa),
        _ => Err(Usage(format!("--lang {v}: en or fa"))),
    }
}

fn verb(words: &[String]) -> Result<Verb, Usage> {
    let Some((first, rest)) = words.split_first() else { return Ok(Verb::Help) };
    let rest: Vec<&str> = rest.iter().map(String::as_str).collect();
    let bad = |what: &str| Err(Usage(format!("{first}: {what}")));
    match first.as_str() {
        "help" | "--help" | "-h" => Ok(Verb::Help),
        "status" => {
            let mut check = false;
            for a in rest {
                match a {
                    "--check" => check = true,
                    _ => return bad(a),
                }
            }
            Ok(Verb::Status { check })
        }
        "connect" => {
            let (mut way, mut wait, mut timeout_s) = (None, true, None);
            let mut i = 0;
            while i < rest.len() {
                match rest[i] {
                    "--auto" => way = Some(Way::Auto),
                    "--route" => {
                        i += 1;
                        let id = rest.get(i).ok_or_else(|| Usage("--route needs an ID".into()))?;
                        way = Some(Way::Route { route_id: id.to_string() });
                    }
                    "--no-wait" => wait = false,
                    "--timeout" => {
                        i += 1;
                        let s = rest.get(i).and_then(|s| s.parse::<u64>().ok()).filter(|s| *s > 0);
                        timeout_s = Some(s.ok_or_else(|| Usage("--timeout needs seconds".into()))?);
                    }
                    a if !a.starts_with('-') && way.is_none() => way = Some(way_of(a)),
                    a => return bad(a),
                }
                i += 1;
            }
            Ok(Verb::Connect { way, wait, timeout_s })
        }
        "disconnect" => none(rest, Verb::Disconnect, first),
        "import" => {
            let (mut from, mut fp) = (None, None);
            let mut i = 0;
            while i < rest.len() {
                match rest[i] {
                    "--trust-fingerprint" => {
                        i += 1;
                        fp = Some(rest.get(i).ok_or_else(|| Usage("--trust-fingerprint needs FP".into()))?.to_string());
                    }
                    "-" if from.is_none() => from = Some(Source::Stdin),
                    a if !a.starts_with('-') && from.is_none() => from = Some(Source::File(PathBuf::from(a))),
                    a => return bad(a),
                }
                i += 1;
            }
            let from = from.ok_or_else(|| Usage("import needs FILE or -".into()))?;
            Ok(Verb::Import { from, trust_fingerprint: fp })
        }
        "trust" => {
            let (mut fp, mut decision) = (None, "trust");
            for a in rest {
                match a {
                    "--once" => decision = "once",
                    "--cancel" => decision = "cancel",
                    "--replace" => decision = "replace",
                    a if !a.starts_with('-') && fp.is_none() => fp = Some(a.to_string()),
                    a => return bad(a),
                }
            }
            let fp = fp.ok_or_else(|| Usage("trust needs FP".into()))?;
            Ok(Verb::Trust { fp, decision })
        }
        "routes" => none(rest, Verb::Routes, first),
        "use" => match rest.as_slice() {
            [w] if !w.starts_with('-') => Ok(Verb::Use { way: way_of(w) }),
            _ => bad("use needs auto or a route ID"),
        },
        "proxy" => {
            let mut url = false;
            for a in rest {
                match a {
                    "--url" => url = true,
                    _ => return bad(a),
                }
            }
            Ok(Verb::Proxy { url })
        }
        "open" => none(rest, Verb::Open, first),
        "quit" => none(rest, Verb::Quit, first),
        "run" => {
            let (mut system_proxy, mut connect) = (false, None);
            for a in rest {
                match a {
                    "--system-proxy" => system_proxy = true,
                    "--connect" => connect = Some(true),
                    "--no-connect" => connect = Some(false),
                    _ => return bad(a),
                }
            }
            Ok(Verb::Run { system_proxy, connect })
        }
        "version" | "--version" => none(rest, Verb::Version, first),
        "address" => none(rest, Verb::Address, first),
        "restore-proxy" | "--restore-proxy" => none(rest, Verb::RestoreProxy, first),
        _ => Err(Usage(format!("unknown command {first}"))),
    }
}

fn none(rest: Vec<&str>, v: Verb, first: &str) -> Result<Verb, Usage> {
    match rest.first() {
        None => Ok(v),
        Some(a) => Err(Usage(format!("{first}: {a}"))),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn p(line: &str) -> Result<Parsed, Usage> {
        parse(line.split_whitespace())
    }

    fn v(line: &str) -> Verb {
        p(line).unwrap().verb
    }

    #[test]
    fn the_parse_table() {
        let route = |id: &str| Some(Way::Route { route_id: id.into() });
        let table: Vec<(&str, Verb)> = vec![
            ("", Verb::Help),
            ("help", Verb::Help),
            ("--help", Verb::Help),
            ("status", Verb::Status { check: false }),
            ("status --check", Verb::Status { check: true }),
            ("connect", Verb::Connect { way: None, wait: true, timeout_s: None }),
            ("connect --auto", Verb::Connect { way: Some(Way::Auto), wait: true, timeout_s: None }),
            ("connect auto", Verb::Connect { way: Some(Way::Auto), wait: true, timeout_s: None }),
            ("connect r1", Verb::Connect { way: route("r1"), wait: true, timeout_s: None }),
            ("connect --route r1 --no-wait", Verb::Connect { way: route("r1"), wait: false, timeout_s: None }),
            ("connect --timeout 30", Verb::Connect { way: None, wait: true, timeout_s: Some(30) }),
            ("disconnect", Verb::Disconnect),
            ("import a.sbp", Verb::Import { from: Source::File("a.sbp".into()), trust_fingerprint: None }),
            ("import -", Verb::Import { from: Source::Stdin, trust_fingerprint: None }),
            (
                "import a.sbpx --trust-fingerprint AB12",
                Verb::Import { from: Source::File("a.sbpx".into()), trust_fingerprint: Some("AB12".into()) },
            ),
            ("trust AB12", Verb::Trust { fp: "AB12".into(), decision: "trust" }),
            ("trust AB12 --once", Verb::Trust { fp: "AB12".into(), decision: "once" }),
            ("trust --cancel AB12", Verb::Trust { fp: "AB12".into(), decision: "cancel" }),
            ("trust AB12 --replace", Verb::Trust { fp: "AB12".into(), decision: "replace" }),
            ("routes", Verb::Routes),
            ("use auto", Verb::Use { way: Way::Auto }),
            ("use r2", Verb::Use { way: Way::Route { route_id: "r2".into() } }),
            ("proxy", Verb::Proxy { url: false }),
            ("proxy --url", Verb::Proxy { url: true }),
            ("open", Verb::Open),
            ("quit", Verb::Quit),
            ("run", Verb::Run { system_proxy: false, connect: None }),
            ("run --system-proxy --no-connect", Verb::Run { system_proxy: true, connect: Some(false) }),
            ("run --connect", Verb::Run { system_proxy: false, connect: Some(true) }),
            ("version", Verb::Version),
            ("restore-proxy", Verb::RestoreProxy),
            ("--restore-proxy", Verb::RestoreProxy),
            ("address", Verb::Address),
        ];
        for (line, want) in table {
            assert_eq!(v(line), want, "{line:?}");
        }
    }

    #[test]
    fn global_flags_stand_anywhere() {
        let x = p("--json status --lang fa --no-start").unwrap();
        assert_eq!(x.verb, Verb::Status { check: false });
        assert_eq!(x.global, Global { json: true, lang: Some(Locale::Fa), no_start: true });
        assert_eq!(p("routes --lang=en").unwrap().global.lang, Some(Locale::En));
    }

    #[test]
    fn what_is_not_ours_is_refused() {
        for line in [
            "frobnicate",
            "status --verbose",
            "import",
            "import a b",
            "import --trust-fingerprint",
            "trust",
            "trust AB --yes",
            "use",
            "use a b",
            "connect --timeout x",
            "connect --timeout 0",
            "connect --route",
            "quit now",
            "--lang de status",
            "run --daemon",
            "address --new",
        ] {
            assert!(p(line).is_err(), "{line:?}");
        }
    }
}
