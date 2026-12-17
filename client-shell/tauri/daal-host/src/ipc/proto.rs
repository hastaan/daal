//! The control channel's protocol (desktop packaging spec M1.3): JSON
//! lines, one request and one answer per line.
//!
//! ```text
//! → {"v":1,"id":7,"cmd":"status"}
//! → {"v":1,"id":8,"cmd":{"open_file":{"path":"/home/u/Downloads/a.sbp"}}}
//! ← {"v":1,"id":7,"ok":true,"result":{…}}
//! ← {"v":1,"id":8,"ok":false,"error":{"code":"busy"}}
//! ```
//!
//! A closed list of commands (an allowlist): nothing a publisher's wizard
//! does, no panic wipe, no diagnostics export, nothing that carries an
//! address. Unknown fields are refused, not ignored. No secret ever goes
//! on a command line (D29): a bundle travels in the `import` request's
//! body, never in argv.

use serde::{Deserialize, Serialize};

pub use daal_desktop_core::connect_wish::Way;

pub const VERSION: u32 = 1;

/// The longest line of any command but `import`.
pub const MAX_LINE: usize = 64 * 1024;

/// The longest `import` line: a plain `.sbp` may carry up to 16 MiB of
/// transport modules (bundle/go/bundle/sbp.go), base64 makes that 4/3 as
/// large, plus room for the rest of the request.
pub const MAX_IMPORT_LINE: usize = (16 * 1024 * 1024usize).div_ceil(3) * 4 + 4 * 1024;

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", deny_unknown_fields)]
pub enum Cmd {
    /// Show the window (create it if a hidden start made none). `token`:
    /// the caller's `XDG_ACTIVATION_TOKEN`, for a Wayland raise.
    Show {
        #[serde(default, skip_serializing_if = "Option::is_none")]
        token: Option<String>,
    },
    /// A `.sbp` / `.sbpx` a file manager opened with Daal: shown in the
    /// window's add sheet. Nothing is imported here.
    OpenFile {
        path: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        token: Option<String>,
    },
    Status,
    /// Connect with `way` (or the recorded one) and wait for the outcome
    /// when `wait`.
    Connect {
        #[serde(default, skip_serializing_if = "Option::is_none")]
        way: Option<Way>,
        #[serde(default)]
        wait: bool,
    },
    Disconnect,
    /// The normal exit: system proxy back, the wish kept. Answers
    /// `busy` while publisher work runs.
    Quit,
    Proxy,
    Routes,
    /// Set the way only.
    Use { way: Way },
    /// A file's bytes (base64) for the headless `daal run` (M2.2). The
    /// bytes travel in the request, never a path or argv (D29). `name` is
    /// never logged.
    Import { name: String, b64: SecretText },
    /// Answer a pending trust prompt: `decision` is `trust`, `once`,
    /// `cancel` or `replace` (M2.2).
    Trust { fp: String, decision: String },
    Version,
    /// This computer's own Daal address (`daal1…`), the public half a
    /// publisher seals a person's file to. Public data: it is meant to be
    /// sent. `daal run` answers it (made at the first ask, as the page's
    /// "Send my address" does); the window app answers `window`.
    Address,
}

impl Cmd {
    /// The command's name, for logs (never its arguments).
    pub fn name(&self) -> &'static str {
        match self {
            Cmd::Show { .. } => "show",
            Cmd::OpenFile { .. } => "open_file",
            Cmd::Status => "status",
            Cmd::Connect { .. } => "connect",
            Cmd::Disconnect => "disconnect",
            Cmd::Quit => "quit",
            Cmd::Proxy => "proxy",
            Cmd::Routes => "routes",
            Cmd::Use { .. } => "use",
            Cmd::Import { .. } => "import",
            Cmd::Trust { .. } => "trust",
            Cmd::Version => "version",
            Cmd::Address => "address",
        }
    }
}

/// A file's bytes in base64 (an `import`): zeroed when dropped, every
/// copy (the CLI's retry clone, the server's parsed request), and never
/// printed by `Debug`. Plain JSON string on the wire.
#[derive(Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(transparent)]
pub struct SecretText(String);

impl SecretText {
    pub fn new(s: String) -> SecretText {
        SecretText(s)
    }
    pub fn as_str(&self) -> &str {
        &self.0
    }
    pub fn len(&self) -> usize {
        self.0.len()
    }
    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

impl Drop for SecretText {
    fn drop(&mut self) {
        use zeroize::Zeroize;
        self.0.zeroize();
    }
}

impl std::fmt::Debug for SecretText {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "SecretText({} bytes)", self.0.len())
    }
}

impl PartialEq<&str> for SecretText {
    fn eq(&self, other: &&str) -> bool {
        self.0 == *other
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Request {
    pub v: u32,
    pub id: u64,
    pub cmd: Cmd,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct ErrorBody {
    pub code: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Response {
    pub v: u32,
    pub id: u64,
    pub ok: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub result: Option<serde_json::Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub error: Option<ErrorBody>,
}

/// The error codes the channel itself answers with.
pub mod code {
    /// The line is not a request of this protocol.
    pub const BAD_REQUEST: &str = "bad_request";
    /// The line is longer than its command allows.
    pub const TOO_LARGE: &str = "too_large";
    /// Another large request (an import) is being read, or publisher
    /// work blocks a quit.
    pub const BUSY: &str = "busy";
    /// A protocol version this side does not speak.
    pub const VERSION: &str = "version";
    /// A command this process does not do (yet, or in this mode).
    pub const UNSUPPORTED: &str = "unsupported";
    /// The command ran and failed.
    pub const FAILED: &str = "failed";
    /// The engine did not start (`engine_unavailable`).
    pub const ENGINE: &str = "engine_unavailable";
    /// `daal run` has no window to show or hand a file to.
    pub const HEADLESS: &str = "headless";
    /// The window app: its page is where a file is added and a new
    /// sender is answered, not the command line.
    pub const WINDOW: &str = "window";
    /// Nothing to connect with yet.
    pub const NO_ROUTES: &str = "no_routes";
    /// `trust`: nothing waits for an answer from that sender.
    pub const NO_PROMPT: &str = "no_prompt";
    /// A named route did not carry.
    pub const NOT_CARRIED: &str = "not_carried";
}

impl Response {
    pub fn ok(id: u64, result: serde_json::Value) -> Response {
        Response { v: VERSION, id, ok: true, result: Some(result), error: None }
    }
    pub fn err(id: u64, code: &str, detail: Option<String>) -> Response {
        Response { v: VERSION, id, ok: false, result: None, error: Some(ErrorBody { code: code.into(), detail }) }
    }
    pub fn error_code(&self) -> Option<&str> {
        self.error.as_ref().map(|e| e.code.as_str())
    }
}

/// Parse one request line. Errors are an answer ready to send (id 0 when
/// the line could not be read far enough to know its id).
pub fn parse_request(line: &[u8]) -> Result<Request, Response> {
    let req: Request = serde_json::from_slice(line).map_err(|_| {
        // The id, if the rest is wrong but the id is there.
        let id = serde_json::from_slice::<serde_json::Value>(line)
            .ok()
            .and_then(|v| v.get("id").and_then(|i| i.as_u64()))
            .unwrap_or(0);
        Response::err(id, code::BAD_REQUEST, None)
    })?;
    if req.v != VERSION {
        return Err(Response::err(req.id, code::VERSION, None));
    }
    let max = if matches!(req.cmd, Cmd::Import { .. }) { MAX_IMPORT_LINE } else { MAX_LINE };
    if line.len() > max {
        return Err(Response::err(req.id, code::TOO_LARGE, None));
    }
    Ok(req)
}

pub fn encode<T: Serialize>(v: &T) -> Vec<u8> {
    let mut b = serde_json::to_vec(v).unwrap_or_default();
    b.push(b'\n');
    b
}

/// A request line, zeroed when dropped. Its buffer is sized up front, so
/// an `import`'s bytes are never left behind in a smaller buffer it grew
/// out of.
pub fn encode_request(req: &Request) -> zeroize::Zeroizing<Vec<u8>> {
    let extra = match &req.cmd {
        Cmd::Import { name, b64 } => name.len() * 6 + b64.len(),
        _ => 0,
    };
    let mut b = zeroize::Zeroizing::new(Vec::with_capacity(256 + extra));
    if serde_json::to_writer(&mut *b, req).is_err() {
        b.clear();
    }
    b.push(b'\n');
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn req(json: &str) -> Result<Request, Response> {
        parse_request(json.as_bytes())
    }

    #[test]
    fn the_allowlist_parses() {
        assert_eq!(req(r#"{"v":1,"id":1,"cmd":"status"}"#).unwrap().cmd, Cmd::Status);
        assert_eq!(req(r#"{"v":1,"id":2,"cmd":{"show":{}}}"#).unwrap().cmd, Cmd::Show { token: None });
        assert_eq!(
            req(r#"{"v":1,"id":3,"cmd":{"open_file":{"path":"/a.sbp"}}}"#).unwrap().cmd,
            Cmd::OpenFile { path: "/a.sbp".into(), token: None }
        );
        assert_eq!(
            req(r#"{"v":1,"id":4,"cmd":{"connect":{"way":{"kind":"route","route_id":"r1"},"wait":true}}}"#).unwrap().cmd,
            Cmd::Connect { way: Some(Way::Route { route_id: "r1".into() }), wait: true }
        );
        assert_eq!(req(r#"{"v":1,"id":5,"cmd":{"connect":{}}}"#).unwrap().cmd, Cmd::Connect { way: None, wait: false });
        for unit in ["disconnect", "quit", "proxy", "routes", "version", "address"] {
            let r = req(&format!(r#"{{"v":1,"id":6,"cmd":"{unit}"}}"#)).unwrap();
            assert_eq!(r.cmd.name(), unit);
        }
    }

    #[test]
    fn unknown_commands_and_fields_are_refused() {
        for bad in [
            r#"{"v":1,"id":9,"cmd":"panic_wipe"}"#,
            r#"{"v":1,"id":9,"cmd":"wizard_provision_run"}"#,
            r#"{"v":1,"id":9,"cmd":"export_diagnostics"}"#,
            r#"{"v":1,"id":9,"cmd":"status","extra":1}"#,
            r#"{"v":1,"id":9,"cmd":{"open_file":{"path":"/a","mode":"x"}}}"#,
            r#"{"v":1,"id":9,"cmd":{"show":{"x":1}}}"#,
            r#"not json"#,
        ] {
            let e = req(bad).unwrap_err();
            assert_eq!(e.error_code(), Some(code::BAD_REQUEST), "{bad}");
        }
        // The id comes back when it could be read.
        assert_eq!(req(r#"{"v":1,"id":9,"cmd":"nope"}"#).unwrap_err().id, 9);
        assert_eq!(req(r#"{"v":2,"id":3,"cmd":"status"}"#).unwrap_err().error_code(), Some(code::VERSION));
    }

    #[test]
    fn line_limits_depend_on_the_command() {
        let pad = "a".repeat(MAX_LINE);
        let big_open = format!(r#"{{"v":1,"id":1,"cmd":{{"open_file":{{"path":"{pad}"}}}}}}"#);
        assert_eq!(req(&big_open).unwrap_err().error_code(), Some(code::TOO_LARGE));
        let import = format!(r#"{{"v":1,"id":2,"cmd":{{"import":{{"name":"a.sbp","b64":"{pad}"}}}}}}"#);
        assert!(req(&import).is_ok());
        assert_eq!(MAX_IMPORT_LINE, 22_369_624 + 4096);
    }

    #[test]
    fn an_import_request_round_trips_and_never_prints_its_bytes() {
        let req = Request { v: VERSION, id: 4, cmd: Cmd::Import { name: String::new(), b64: SecretText::new("Ynl0ZXM=".into()) } };
        let line = encode_request(&req);
        assert_eq!(line.last(), Some(&b'\n'));
        assert_eq!(parse_request(&line[..line.len() - 1]).unwrap(), req);
        assert!(!format!("{req:?}").contains("Ynl0ZXM="));
    }

    #[test]
    fn answers_encode_as_one_line() {
        let ok = encode(&Response::ok(7, serde_json::json!({"state":"idle"})));
        assert_eq!(ok, b"{\"v\":1,\"id\":7,\"ok\":true,\"result\":{\"state\":\"idle\"}}\n");
        let err = encode(&Response::err(8, code::BUSY, None));
        assert_eq!(err, b"{\"v\":1,\"id\":8,\"ok\":false,\"error\":{\"code\":\"busy\"}}\n");
    }
}
