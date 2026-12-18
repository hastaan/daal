//! The control channel (desktop packaging spec D7, M1.3).
//!
//! The first instance serves it; a second start of the app, the
//! installer's `--quit` and (M2) the `daal` command talk to it. Linux: a
//! Unix socket (`unix.rs`); Windows: a named pipe (`windows.rs`). Both
//! carry the same JSON lines ([`proto`]).
//!
//! Limits, so a local client cannot make a low-RAM PC page: at most
//! [`MAX_CONNECTIONS`] at once, one thread each; a request line must
//! arrive within [`READ_TIMEOUT`] (Unix); lines are at most 64 KiB except
//! one `import` at a time (up to [`proto::MAX_IMPORT_LINE`]), whose buffer
//! is freed after the call.

pub mod proto;
#[cfg(unix)]
pub mod unix;
#[cfg(windows)]
pub mod windows;

use std::io::{BufRead, BufReader, Read, Write};
use std::path::Path;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::Duration;

use proto::{code, Cmd, Request, Response};

pub const MAX_CONNECTIONS: usize = 8;
pub const READ_TIMEOUT: Duration = Duration::from_secs(10);
/// How long a second start (with a file), `--quit` and the CLI keep
/// trying while the first Daal is still starting. The channel is bound in
/// the app's setup, after the system proxy's lock (up to
/// `sysproxy::START_LOCK_WAIT`, 5 s, at a login), the engine's load and
/// init (seconds on an old PC) and the Tauri build: 30 s covers that, so
/// a `.sbp` opened while Daal starts at login is not dropped and an
/// installer's `--quit` does not take the kill path.
pub const CONNECT_RETRY: Duration = Duration::from_secs(30);
/// A bare second start (show the window): shorter, it only raises a
/// window the first start shows or keeps in the tray anyway.
pub const SHOW_RETRY: Duration = Duration::from_secs(10);

/// A failed command's answer.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CmdError {
    pub code: String,
    /// Already scrubbed by the handler (cmdlog::scrub); may be shown.
    pub detail: Option<String>,
}

impl CmdError {
    pub fn new(code: &str) -> CmdError {
        CmdError { code: code.into(), detail: None }
    }
    pub fn with(code: &str, detail: impl Into<String>) -> CmdError {
        CmdError { code: code.into(), detail: Some(detail.into()) }
    }
}

/// What the serving process does with a command. Runs on the
/// connection's own thread, never the UI thread.
pub trait Handler: Send + Sync + 'static {
    fn handle(&self, cmd: Cmd) -> Result<serde_json::Value, CmdError>;

    /// Called once the answer to `cmd` (by name) has been written: a
    /// `quit` ends the process only after its caller has the answer.
    fn after_answer(&self, _cmd: &'static str, _ok: bool) {}
}

/// The shared limits of one server.
#[derive(Default)]
pub struct Limits {
    connections: AtomicUsize,
    big_line: AtomicBool,
}

struct ConnSlot(Arc<Limits>);

impl Drop for ConnSlot {
    fn drop(&mut self) {
        self.0.connections.fetch_sub(1, Ordering::SeqCst);
    }
}

impl Limits {
    fn take_slot(self: &Arc<Self>) -> Option<ConnSlot> {
        let n = self.connections.fetch_add(1, Ordering::SeqCst);
        if n >= MAX_CONNECTIONS {
            self.connections.fetch_sub(1, Ordering::SeqCst);
            return None;
        }
        Some(ConnSlot(self.clone()))
    }
}

struct BigLine<'a>(&'a AtomicBool);

impl Drop for BigLine<'_> {
    fn drop(&mut self) {
        self.0.store(false, Ordering::SeqCst);
    }
}

/// One request line, zeroed when dropped (an `import` carries a file's
/// bytes). `_big`: held while a long line is read **and handled**, so a
/// second long `import` is turned away until the first is done.
struct Line<'a> {
    buf: zeroize::Zeroizing<Vec<u8>>,
    _big: Option<BigLine<'a>>,
}

impl std::fmt::Debug for Line<'_> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "Line({} bytes)", self.buf.len())
    }
}

/// `buf.extend_from_slice(chunk)`, but a buffer it grows out of is zeroed
/// before it is freed (a plain `Vec` would leave earlier parts of an
/// import in freed memory at every doubling).
fn push_zeroizing(buf: &mut zeroize::Zeroizing<Vec<u8>>, chunk: &[u8]) {
    if buf.capacity() - buf.len() < chunk.len() {
        let want = (buf.len() + chunk.len()).max(buf.capacity() * 2);
        let mut grown = zeroize::Zeroizing::new(Vec::with_capacity(want));
        grown.extend_from_slice(buf);
        // The old buffer is zeroed as it drops here.
        *buf = grown;
    }
    buf.extend_from_slice(chunk);
}

/// Read one line: at most [`proto::MAX_LINE`] bytes, or more (up to
/// the import limit) only while no other connection reads or handles a
/// long one. `Ok(None)` at a clean end; `Err(answer)` when the line is
/// refused.
fn read_line<'a, R: BufRead>(r: &mut R, limits: &'a Limits) -> std::io::Result<Result<Option<Line<'a>>, Response>> {
    let mut buf = zeroize::Zeroizing::new(Vec::with_capacity(1024));
    let mut big: Option<BigLine<'a>> = None;
    loop {
        let avail = match r.fill_buf() {
            Ok(b) => b,
            Err(e) if e.kind() == std::io::ErrorKind::Interrupted => continue,
            Err(e) => return Err(e),
        };
        if avail.is_empty() {
            return Ok(Ok(if buf.is_empty() { None } else { Some(Line { buf, _big: big }) }));
        }
        let (chunk, done) = match avail.iter().position(|&b| b == b'\n') {
            Some(i) => (&avail[..i], Some(i + 1)),
            None => (avail, None),
        };
        let take = chunk.len();
        push_zeroizing(&mut buf, chunk);
        r.consume(done.unwrap_or(take));
        if buf.len() > proto::MAX_LINE && big.is_none() {
            if limits.big_line.swap(true, Ordering::SeqCst) {
                return Ok(Err(Response::err(0, code::BUSY, None)));
            }
            big = Some(BigLine(&limits.big_line));
        }
        if buf.len() > proto::MAX_IMPORT_LINE {
            return Ok(Err(Response::err(0, code::TOO_LARGE, None)));
        }
        if done.is_some() {
            return Ok(Ok(Some(Line { buf, _big: big })));
        }
    }
}

/// Serve one connection: requests in, answers out, until the client
/// closes, a line is refused, or a read times out.
pub fn serve_conn<S: Read + Write>(stream: S, handler: &dyn Handler, limits: &Limits) {
    let mut r = BufReader::with_capacity(64 * 1024, stream);
    loop {
        let line = match read_line(&mut r, limits) {
            Ok(Ok(Some(l))) => l,
            Ok(Ok(None)) | Err(_) => return,
            Ok(Err(refused)) => {
                log::info!("ipc: a request was refused: {}", refused.error_code().unwrap_or(""));
                let _ = r.get_mut().write_all(&proto::encode(&refused));
                return;
            }
        };
        let mut done: Option<(&'static str, bool)> = None;
        let answer = match proto::parse_request(&line.buf) {
            Ok(Request { id, cmd, .. }) => {
                // The text goes (zeroed); a long line's slot stays taken
                // until the command is done.
                let Line { buf, _big: big } = line;
                drop(buf);
                let name = cmd.name();
                let handled = handler.handle(cmd);
                drop(big);
                match handled {
                    Ok(v) => {
                        log::info!("ipc: {name} ok");
                        done = Some((name, true));
                        Response::ok(id, v)
                    }
                    Err(e) => {
                        log::info!("ipc: {name} {}", e.code);
                        done = Some((name, false));
                        Response::err(id, &e.code, e.detail)
                    }
                }
            }
            Err(refused) => {
                log::info!("ipc: a request was refused: {}", refused.error_code().unwrap_or(""));
                refused
            }
        };
        let written = r.get_mut().write_all(&proto::encode(&answer)).and_then(|_| r.get_mut().flush()).is_ok();
        if let Some((name, ok)) = done {
            handler.after_answer(name, ok);
        }
        if !written {
            return;
        }
    }
}

/// Hand an accepted connection to its own thread, or turn it away (busy)
/// when [`MAX_CONNECTIONS`] are being served.
pub fn spawn_conn<S: Read + Write + Send + 'static>(mut stream: S, handler: Arc<dyn Handler>, limits: Arc<Limits>) {
    let Some(slot) = limits.take_slot() else {
        let _ = stream.write_all(&proto::encode(&Response::err(0, code::BUSY, None)));
        return;
    };
    let _ = std::thread::Builder::new().name("daal-ipc".into()).spawn(move || {
        let _slot = slot;
        serve_conn(stream, handler.as_ref(), &limits);
    });
}

/// Serve the channel for `state_dir` on threads of its own. Call only
/// in the process that holds the instance lock: on Linux a socket file
/// already there is from a Daal that is gone and is replaced.
pub fn start(state_dir: &Path, handler: Arc<dyn Handler>) -> std::io::Result<()> {
    #[cfg(unix)]
    {
        let l = unix::bind(state_dir)?;
        unix::serve(l, handler);
        Ok(())
    }
    #[cfg(windows)]
    {
        let _ = state_dir;
        windows::serve(handler)
    }
}

/// Why a client could not get an answer.
#[derive(Debug)]
pub enum ClientError {
    /// No instance listens (nothing to hand the request to).
    NotRunning,
    /// Something listens but is not this user's Daal: nothing was sent.
    Refused,
    Io(std::io::Error),
    /// The answer was not a response of this protocol.
    BadAnswer,
}

/// Send one request and read its answer. `connect_for`: how long to keep
/// trying to reach a listener that is still binding. `answer_within`:
/// how long to wait for the answer once connected (None: no limit); past
/// it the call fails with `Io(TimedOut)`, so a wedged first instance
/// never hangs a second start, `--quit` or the installer that waits on it.
pub fn request(state_dir: &Path, cmd: Cmd, connect_for: Duration, answer_within: Option<Duration>) -> Result<Response, ClientError> {
    let req = Request { v: proto::VERSION, id: 1, cmd };
    #[cfg(unix)]
    {
        let stream = unix::connect(state_dir, connect_for, answer_within)?;
        exchange(stream, &req)
    }
    #[cfg(windows)]
    {
        let _ = state_dir;
        let stream = windows::connect(connect_for)?;
        match answer_within {
            None => exchange(stream, &req),
            Some(limit) => exchange_within(stream, req, limit),
        }
    }
}

/// [`exchange`] on a thread of its own, given up after `limit`. Pipe reads
/// on Windows are synchronous and have no timeout of their own. On a
/// timeout the stuck thread is left blocked in its read: every caller
/// (a second start, `--quit`, the CLI) exits right after the answer.
pub fn exchange_within<S: Read + Write + Send + 'static>(stream: S, req: Request, limit: Duration) -> Result<Response, ClientError> {
    let (tx, rx) = std::sync::mpsc::channel();
    std::thread::Builder::new()
        .name("daal-ipc-client".into())
        .spawn(move || {
            let _ = tx.send(exchange(stream, &req));
        })
        .map_err(ClientError::Io)?;
    match rx.recv_timeout(limit) {
        Ok(r) => r,
        Err(_) => Err(ClientError::Io(std::io::Error::new(std::io::ErrorKind::TimedOut, "no answer in time"))),
    }
}

/// One request and its answer over an open stream.
pub fn exchange<S: Read + Write>(mut stream: S, req: &Request) -> Result<Response, ClientError> {
    stream.write_all(&proto::encode_request(req)).map_err(ClientError::Io)?;
    stream.flush().map_err(ClientError::Io)?;
    let mut r = BufReader::new(stream);
    let mut line = Vec::new();
    // Answers are small (status, routes); 1 MiB bounds a broken server.
    (&mut r).take(1024 * 1024).read_until(b'\n', &mut line).map_err(ClientError::Io)?;
    let resp: Response = serde_json::from_slice(&line).map_err(|_| ClientError::BadAnswer)?;
    if resp.id != req.id && resp.id != 0 {
        return Err(ClientError::BadAnswer);
    }
    Ok(resp)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Mutex;

    /// A handler that records the commands it ran.
    struct Rec(Mutex<Vec<String>>);

    impl Handler for Rec {
        fn handle(&self, cmd: Cmd) -> Result<serde_json::Value, CmdError> {
            self.0.lock().unwrap().push(cmd.name().into());
            match cmd {
                Cmd::Quit => Err(CmdError::new(code::BUSY)),
                _ => Ok(serde_json::json!({"done": cmd.name()})),
            }
        }
    }

    /// An in-memory duplex: reads `input`, collects what is written.
    struct Duplex {
        input: std::io::Cursor<Vec<u8>>,
        out: Vec<u8>,
    }
    impl Read for Duplex {
        fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
            self.input.read(b)
        }
    }
    impl Write for Duplex {
        fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
            self.out.extend_from_slice(b);
            Ok(b.len())
        }
        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    fn run(input: &[u8]) -> (Vec<Response>, Vec<String>) {
        let h = Rec(Mutex::new(vec![]));
        let mut d = Duplex { input: std::io::Cursor::new(input.to_vec()), out: vec![] };
        serve_conn(&mut d, &h, &Limits::default());
        let answers = d
            .out
            .split(|&b| b == b'\n')
            .filter(|l| !l.is_empty())
            .map(|l| serde_json::from_slice(l).unwrap())
            .collect();
        (answers, h.0.into_inner().unwrap())
    }

    #[test]
    fn requests_in_answers_out() {
        let (a, ran) = run(b"{\"v\":1,\"id\":1,\"cmd\":\"status\"}\n{\"v\":1,\"id\":2,\"cmd\":\"quit\"}\n{\"v\":1,\"id\":3,\"cmd\":\"nope\"}\n");
        assert_eq!(ran, vec!["status", "quit"]);
        assert_eq!(a.len(), 3);
        assert!(a[0].ok && a[0].id == 1);
        assert_eq!((a[1].id, a[1].error_code()), (2, Some(code::BUSY)));
        assert_eq!((a[2].id, a[2].error_code()), (3, Some(code::BAD_REQUEST)));
    }

    #[test]
    fn an_overlong_line_is_refused_and_ends_the_connection() {
        let mut big = vec![b'x'; proto::MAX_IMPORT_LINE + 10];
        big.push(b'\n');
        big.extend_from_slice(b"{\"v\":1,\"id\":1,\"cmd\":\"status\"}\n");
        let (a, ran) = run(&big);
        assert!(ran.is_empty());
        assert_eq!(a.len(), 1);
        assert_eq!(a[0].error_code(), Some(code::TOO_LARGE));
    }

    #[test]
    fn only_one_long_line_is_read_at_a_time() {
        let limits = Limits::default();
        limits.big_line.store(true, Ordering::SeqCst);
        let mut line = vec![b'x'; proto::MAX_LINE + 1];
        line.push(b'\n');
        let mut r = BufReader::new(std::io::Cursor::new(line));
        let got = read_line(&mut r, &limits).unwrap().unwrap_err();
        assert_eq!(got.error_code(), Some(code::BUSY));
        // Once free, the same line is read (and the flag given back).
        limits.big_line.store(false, Ordering::SeqCst);
        let mut line = vec![b'x'; proto::MAX_LINE + 1];
        line.push(b'\n');
        let mut r = BufReader::new(std::io::Cursor::new(line));
        let held = read_line(&mut r, &limits).unwrap().unwrap().unwrap();
        // The slot stays taken while the line is held (it is handled).
        assert!(limits.big_line.load(Ordering::SeqCst));
        drop(held);
        assert!(!limits.big_line.load(Ordering::SeqCst));
    }

    #[test]
    fn a_growing_line_keeps_every_byte() {
        let mut buf = zeroize::Zeroizing::new(Vec::with_capacity(4));
        for c in [&b"abc"[..], b"defgh", b"", b"ijklmnopqrstuvwxyz"] {
            push_zeroizing(&mut buf, c);
        }
        assert_eq!(&buf[..], b"abcdefghijklmnopqrstuvwxyz");
    }

    /// A server that never answers: the client gives up in time.
    struct Mute;
    impl Read for Mute {
        fn read(&mut self, _b: &mut [u8]) -> std::io::Result<usize> {
            std::thread::sleep(Duration::from_secs(3600));
            Ok(0)
        }
    }
    impl Write for Mute {
        fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
            Ok(b.len())
        }
        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    #[test]
    fn a_wedged_server_does_not_hang_the_client() {
        let t = std::time::Instant::now();
        let req = Request { v: proto::VERSION, id: 1, cmd: Cmd::Quit };
        match exchange_within(Mute, req, Duration::from_millis(200)) {
            Err(ClientError::Io(e)) => assert_eq!(e.kind(), std::io::ErrorKind::TimedOut),
            other => panic!("{other:?}"),
        }
        assert!(t.elapsed() < Duration::from_secs(5));
        // A server that answers is read as before.
        let d = Duplex { input: std::io::Cursor::new(b"{\"v\":1,\"id\":1,\"ok\":true,\"result\":{}}\n".to_vec()), out: vec![] };
        let req = Request { v: proto::VERSION, id: 1, cmd: Cmd::Status };
        assert!(exchange_within(d, req, Duration::from_secs(5)).unwrap().ok);
    }

    #[test]
    fn at_most_eight_connections() {
        let limits = Arc::new(Limits::default());
        let slots: Vec<_> = (0..MAX_CONNECTIONS).map(|_| limits.take_slot().unwrap()).collect();
        assert!(limits.take_slot().is_none());
        drop(slots);
        assert!(limits.take_slot().is_some());
    }
}
