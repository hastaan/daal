//! `daal`: the Daal command (desktop packaging spec M2). It talks to the
//! running Daal (the window app or `daal run`) over the control channel,
//! starts the window app when that is natural, and runs Daal without a
//! window (`daal run`). No window library is linked
//! (tools/check-cli-linkage.sh).
//!
//! Nothing secret is ever an argument or an environment variable (D29):
//! `import` reads a file or stdin and sends the bytes.

mod args;
mod client;
mod exit;
mod i18n;
mod logger;
mod render;
mod run;

use args::Verb;
use i18n::{t, Locale};

const HELP: [(&str, &str); 15] = [
    ("status [--check]", "cli.help.status"),
    ("connect [auto|ROUTE]", "cli.help.connect"),
    ("disconnect", "cli.help.disconnect"),
    ("import FILE|-", "cli.help.import"),
    ("trust FP", "cli.help.trust"),
    ("routes", "cli.help.routes"),
    ("use auto|ROUTE", "cli.help.use"),
    ("proxy [--url]", "cli.help.proxy"),
    ("open", "cli.help.open"),
    ("quit", "cli.help.quit"),
    ("run", "cli.help.run"),
    ("version", "cli.help.version"),
    ("address", "cli.help.address"),
    ("restore-proxy", "cli.help.restore_proxy"),
    ("help", "cli.help.usage"),
];

fn help(l: Locale) -> Vec<String> {
    let mut out = vec![t(l, "cli.help.usage"), String::new()];
    for (cmd, key) in HELP.iter().take(HELP.len() - 1) {
        out.push(format!("  {cmd:<22} {}", t(l, key)));
    }
    out.push(String::new());
    out.push(t(l, "cli.help.options"));
    out
}

fn main() {
    let parsed = match args::parse(std::env::args().skip(1)) {
        Ok(p) => p,
        Err(args::Usage(why)) => {
            let l = i18n::choose(None);
            eprintln!("daal: {why}");
            eprintln!("{}", t(l, "cli.usage"));
            std::process::exit(exit::USAGE);
        }
    };
    let l = i18n::choose(parsed.global.lang);
    let state_dir = daal_host::paths::default_state_dir();
    let code = match &parsed.verb {
        Verb::Help => {
            for line in help(l) {
                println!("{line}");
            }
            exit::OK
        }
        Verb::Run { system_proxy, connect } => {
            logger::init(log::LevelFilter::Info);
            run::run(run::Options { system_proxy: *system_proxy, connect: *connect }, l)
        }
        Verb::RestoreProxy => {
            logger::init(log::LevelFilter::Warn);
            daal_desktop_core::sysproxy::restore_for_exit(&state_dir)
        }
        verb => {
            logger::init(log::LevelFilter::Warn);
            let mut link = client::Channel { state_dir };
            let r = client::run_verb(&mut link, &parsed.global, l, verb);
            for line in &r.out {
                println!("{line}");
            }
            for line in &r.err {
                eprintln!("{line}");
            }
            r.code
        }
    };
    std::process::exit(code);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn help_is_one_short_line_per_verb() {
        for l in [Locale::En, Locale::Fa] {
            let h = help(l);
            assert_eq!(h.len(), 2 + 14 + 2);
            for line in &h {
                assert!(line.chars().count() <= 100, "{line}");
            }
        }
    }
}
