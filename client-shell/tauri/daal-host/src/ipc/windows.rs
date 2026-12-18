//! The control channel on Windows: a named pipe `\\.\pipe\daal-<SID>`
//! (desktop packaging spec M1.3).
//!
//! * Only this user can open it: the pipe's DACL is `D:P(A;;GA;;;<SID>)`
//!   (protected, one allow entry for the user's own SID), and
//!   `PIPE_REJECT_REMOTE_CLIENTS` keeps it off the network.
//! * The first instance is created with `FILE_FLAG_FIRST_PIPE_INSTANCE`.
//!   Pipe names are one namespace for every session and user: if the name
//!   is taken (another process squats it), the app runs WITHOUT a control
//!   channel and says so in its log. It never retries under another name,
//!   which no client would look for.
//! * The client opens the pipe with `SECURITY_SQOS_PRESENT |
//!   SECURITY_IDENTIFICATION`, so a squatting server cannot impersonate
//!   the client's token, and it checks with `GetNamedPipeServerProcessId`
//!   that the server runs as this same user before it sends anything.
//!
//! Hand declarations, as in `sysproxy/windows.rs`: their layout is the
//! one written here. Compiled for Windows only (spike S1 checks it with
//! the x86_64-pc-windows-gnu target); exercised in the Windows VM.
//!
//! * The accept loop makes the next instance before it hands a connected
//!   one to its thread, so the name is never released while Daal runs.
//!
//! Known limit: reads are synchronous, so there is no 10 s timeout for a
//! request line here (a connected client of the same user that sends
//! nothing holds one of the eight connection slots until it closes). The
//! client side bounds its wait for the answer (`ipc::exchange_within`).

#![allow(unsafe_code)]

use std::ffi::c_void;
use std::io::{Read, Write};
use std::sync::Arc;
use std::time::{Duration, Instant};

use super::{ClientError, Handler, Limits};

type Handle = *mut c_void;
const INVALID_HANDLE_VALUE: Handle = -1isize as Handle;

const PIPE_ACCESS_DUPLEX: u32 = 0x0000_0003;
const FILE_FLAG_FIRST_PIPE_INSTANCE: u32 = 0x0008_0000;
const PIPE_TYPE_BYTE: u32 = 0x0000_0000;
const PIPE_READMODE_BYTE: u32 = 0x0000_0000;
const PIPE_WAIT: u32 = 0x0000_0000;
const PIPE_REJECT_REMOTE_CLIENTS: u32 = 0x0000_0008;
const PIPE_UNLIMITED_INSTANCES: u32 = 255;
const GENERIC_READ: u32 = 0x8000_0000;
const GENERIC_WRITE: u32 = 0x4000_0000;
const OPEN_EXISTING: u32 = 3;
const SECURITY_SQOS_PRESENT: u32 = 0x0010_0000;
const SECURITY_IDENTIFICATION: u32 = 0x0001_0000;
const ERROR_FILE_NOT_FOUND: u32 = 2;
const ERROR_BROKEN_PIPE: u32 = 109;
const ERROR_PIPE_BUSY: u32 = 231;
const ERROR_PIPE_CONNECTED: u32 = 535;
const TOKEN_QUERY: u32 = 0x0008;
const TOKEN_USER_CLASS: u32 = 1;
const PROCESS_QUERY_LIMITED_INFORMATION: u32 = 0x1000;
const SDDL_REVISION_1: u32 = 1;
/// `SE_KERNEL_OBJECT`
const SE_KERNEL_OBJECT: u32 = 6;
const OWNER_SECURITY_INFORMATION: u32 = 1;
/// `WinBuiltinAdministratorsSid`
const WIN_BUILTIN_ADMINISTRATORS_SID: u32 = 26;
/// `ASFW_ANY`
const ASFW_ANY: u32 = 0xFFFF_FFFF;

#[repr(C)]
struct SecurityAttributes {
    n_length: u32,
    lp_security_descriptor: *mut c_void,
    b_inherit_handle: i32,
}

#[link(name = "kernel32")]
extern "system" {
    fn CreateNamedPipeW(
        name: *const u16,
        open_mode: u32,
        pipe_mode: u32,
        max_instances: u32,
        out_buffer_size: u32,
        in_buffer_size: u32,
        default_timeout: u32,
        security_attributes: *mut SecurityAttributes,
    ) -> Handle;
    fn ConnectNamedPipe(pipe: Handle, overlapped: *mut c_void) -> i32;
    fn DisconnectNamedPipe(pipe: Handle) -> i32;
    fn FlushFileBuffers(h: Handle) -> i32;
    fn ReadFile(h: Handle, buf: *mut c_void, n: u32, read: *mut u32, overlapped: *mut c_void) -> i32;
    fn WriteFile(h: Handle, buf: *const c_void, n: u32, written: *mut u32, overlapped: *mut c_void) -> i32;
    fn CloseHandle(h: Handle) -> i32;
    fn GetLastError() -> u32;
    fn CreateFileW(
        name: *const u16,
        access: u32,
        share: u32,
        security_attributes: *mut c_void,
        disposition: u32,
        flags: u32,
        template: Handle,
    ) -> Handle;
    fn WaitNamedPipeW(name: *const u16, timeout_ms: u32) -> i32;
    fn GetNamedPipeServerProcessId(pipe: Handle, pid: *mut u32) -> i32;
    fn GetCurrentProcess() -> Handle;
    fn OpenProcess(access: u32, inherit: i32, pid: u32) -> Handle;
    fn LocalFree(h: *mut c_void) -> *mut c_void;
}

#[link(name = "advapi32")]
extern "system" {
    fn OpenProcessToken(process: Handle, access: u32, token: *mut Handle) -> i32;
    fn GetTokenInformation(token: Handle, class: u32, info: *mut c_void, len: u32, ret_len: *mut u32) -> i32;
    fn ConvertSidToStringSidW(sid: *mut c_void, out: *mut *mut u16) -> i32;
    fn ConvertStringSecurityDescriptorToSecurityDescriptorW(
        sddl: *const u16,
        revision: u32,
        out: *mut *mut c_void,
        size: *mut u32,
    ) -> i32;
    fn EqualSid(a: *mut c_void, b: *mut c_void) -> i32;
    fn GetSecurityInfo(
        handle: Handle,
        object_type: u32,
        info: u32,
        owner: *mut *mut c_void,
        group: *mut *mut c_void,
        dacl: *mut *mut c_void,
        sacl: *mut *mut c_void,
        sd: *mut *mut c_void,
    ) -> u32;
    fn IsWellKnownSid(sid: *mut c_void, kind: u32) -> i32;
}

#[link(name = "user32")]
extern "system" {
    fn AllowSetForegroundWindow(pid: u32) -> i32;
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn last_error() -> std::io::Error {
    // SAFETY: reads the calling thread's last-error value.
    std::io::Error::from_raw_os_error(unsafe { GetLastError() } as i32)
}

/// A kernel handle closed on drop.
struct Owned(Handle);

// SAFETY: a kernel handle may be used from any thread; each `Owned` has
// one user at a time (the accept thread, then one connection thread).
unsafe impl Send for Owned {}

impl Drop for Owned {
    fn drop(&mut self) {
        if !self.0.is_null() && self.0 != INVALID_HANDLE_VALUE {
            // SAFETY: a handle this value owns, closed once.
            unsafe { CloseHandle(self.0) };
        }
    }
}

/// A process token's user (TOKEN_USER), kept in an aligned buffer: the
/// SID pointer inside points into the same buffer.
struct TokenUser(Vec<u64>);

impl TokenUser {
    fn of_process(process: Handle) -> std::io::Result<TokenUser> {
        let mut token: Handle = std::ptr::null_mut();
        // SAFETY: `token` receives a handle we own and close below.
        if unsafe { OpenProcessToken(process, TOKEN_QUERY, &mut token) } == 0 {
            return Err(last_error());
        }
        let token = Owned(token);
        let mut len: u32 = 0;
        // SAFETY: a size query with no buffer.
        unsafe { GetTokenInformation(token.0, TOKEN_USER_CLASS, std::ptr::null_mut(), 0, &mut len) };
        if len == 0 {
            return Err(last_error());
        }
        let mut buf = vec![0u64; (len as usize).div_ceil(8)];
        // SAFETY: `buf` is at least `len` bytes and 8-byte aligned.
        let ok = unsafe { GetTokenInformation(token.0, TOKEN_USER_CLASS, buf.as_mut_ptr() as *mut c_void, len, &mut len) };
        if ok == 0 {
            return Err(last_error());
        }
        Ok(TokenUser(buf))
    }

    /// `TOKEN_USER.User.Sid`: the first field of the structure.
    fn sid(&self) -> *mut c_void {
        // SAFETY: the buffer starts with a TOKEN_USER whose first field is
        // the SID pointer (pointer-sized, aligned).
        unsafe { *(self.0.as_ptr() as *const *mut c_void) }
    }

    fn sid_string(&self) -> std::io::Result<String> {
        let mut out: *mut u16 = std::ptr::null_mut();
        // SAFETY: a valid SID; `out` receives a LocalAlloc'd string we free.
        if unsafe { ConvertSidToStringSidW(self.sid(), &mut out) } == 0 {
            return Err(last_error());
        }
        let mut n = 0usize;
        // SAFETY: NUL-terminated wide string from the call above.
        let s = unsafe {
            while *out.add(n) != 0 {
                n += 1;
            }
            String::from_utf16_lossy(std::slice::from_raw_parts(out, n))
        };
        // SAFETY: allocated by ConvertSidToStringSidW.
        unsafe { LocalFree(out as *mut c_void) };
        Ok(s)
    }
}

fn own_user() -> std::io::Result<TokenUser> {
    // SAFETY: the pseudo-handle of this process needs no closing.
    TokenUser::of_process(unsafe { GetCurrentProcess() })
}

/// Is the kernel object behind `h` owned by this user? An elevated
/// process of this user gives its objects to BUILTIN\Administrators,
/// which counts too (an administrator can do anything here anyway).
/// `h` needs READ_CONTROL. Any failure is "no".
pub fn kernel_object_is_ours(h: Handle) -> bool {
    let Ok(me) = own_user() else { return false };
    let mut owner: *mut c_void = std::ptr::null_mut();
    let mut sd: *mut c_void = std::ptr::null_mut();
    // SAFETY: `owner` points into `sd`, a LocalAlloc'd descriptor freed
    // below; the other outputs are not asked for.
    let rc = unsafe {
        GetSecurityInfo(
            h,
            SE_KERNEL_OBJECT,
            OWNER_SECURITY_INFORMATION,
            &mut owner,
            std::ptr::null_mut(),
            std::ptr::null_mut(),
            std::ptr::null_mut(),
            &mut sd,
        )
    };
    if rc != 0 || owner.is_null() {
        return false;
    }
    // SAFETY: two valid SIDs (ours in `me`, the owner inside `sd`).
    let ours = unsafe { EqualSid(me.sid(), owner) != 0 || IsWellKnownSid(owner, WIN_BUILTIN_ADMINISTRATORS_SID) != 0 };
    // SAFETY: allocated by GetSecurityInfo.
    unsafe { LocalFree(sd) };
    ours
}

/// This user's SID as a string (`S-1-5-21-…`).
pub fn user_sid() -> std::io::Result<String> {
    own_user()?.sid_string()
}

/// `\\.\pipe\daal-<SID>` for this user.
pub fn pipe_name() -> std::io::Result<String> {
    Ok(format!(r"\\.\pipe\daal-{}", own_user()?.sid_string()?))
}

/// A connected pipe end.
pub struct Pipe {
    h: Owned,
    server: bool,
}

impl Read for Pipe {
    fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
        let mut n: u32 = 0;
        let len = buf.len().min(u32::MAX as usize) as u32;
        // SAFETY: `buf` is valid for `len` bytes; synchronous call.
        let ok = unsafe { ReadFile(self.h.0, buf.as_mut_ptr() as *mut c_void, len, &mut n, std::ptr::null_mut()) };
        if ok == 0 {
            // SAFETY: right after the failing call.
            let e = unsafe { GetLastError() };
            if e == ERROR_BROKEN_PIPE {
                return Ok(0);
            }
            return Err(std::io::Error::from_raw_os_error(e as i32));
        }
        Ok(n as usize)
    }
}

impl Write for Pipe {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        let mut n: u32 = 0;
        let len = buf.len().min(u32::MAX as usize) as u32;
        // SAFETY: `buf` is valid for `len` bytes; synchronous call.
        let ok = unsafe { WriteFile(self.h.0, buf.as_ptr() as *const c_void, len, &mut n, std::ptr::null_mut()) };
        if ok == 0 {
            return Err(last_error());
        }
        Ok(n as usize)
    }
    fn flush(&mut self) -> std::io::Result<()> {
        // SAFETY: our handle.
        unsafe { FlushFileBuffers(self.h.0) };
        Ok(())
    }
}

impl Drop for Pipe {
    fn drop(&mut self) {
        if self.server {
            // SAFETY: our server end; the client is done with it.
            unsafe {
                FlushFileBuffers(self.h.0);
                DisconnectNamedPipe(self.h.0);
            }
        }
    }
}

/// The pipe's security attributes: only this user (`D:P(A;;GA;;;SID)`).
struct Dacl(*mut c_void);

// SAFETY: a LocalAlloc'd descriptor, read only, moved once into the
// accept thread.
unsafe impl Send for Dacl {}

impl Dacl {
    fn for_user(sid: &str) -> std::io::Result<Dacl> {
        let sddl = wide(&format!("D:P(A;;GA;;;{sid})"));
        let mut sd: *mut c_void = std::ptr::null_mut();
        // SAFETY: a NUL-terminated SDDL string; `sd` receives a
        // LocalAlloc'd descriptor freed in drop.
        let ok = unsafe {
            ConvertStringSecurityDescriptorToSecurityDescriptorW(sddl.as_ptr(), SDDL_REVISION_1, &mut sd, std::ptr::null_mut())
        };
        if ok == 0 {
            return Err(last_error());
        }
        Ok(Dacl(sd))
    }
}

impl Drop for Dacl {
    fn drop(&mut self) {
        // SAFETY: allocated by ConvertStringSecurityDescriptor…W.
        unsafe { LocalFree(self.0) };
    }
}

fn create_instance(name: &[u16], dacl: &Dacl, first: bool) -> std::io::Result<Owned> {
    let mut sa = SecurityAttributes {
        n_length: std::mem::size_of::<SecurityAttributes>() as u32,
        lp_security_descriptor: dacl.0,
        b_inherit_handle: 0,
    };
    let open_mode = PIPE_ACCESS_DUPLEX | if first { FILE_FLAG_FIRST_PIPE_INSTANCE } else { 0 };
    // SAFETY: a NUL-terminated name and valid security attributes that
    // live across the call.
    let h = unsafe {
        CreateNamedPipeW(
            name.as_ptr(),
            open_mode,
            PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
            PIPE_UNLIMITED_INSTANCES,
            64 * 1024,
            64 * 1024,
            0,
            &mut sa,
        )
    };
    if h == INVALID_HANDLE_VALUE {
        return Err(last_error());
    }
    Ok(Owned(h))
}

/// The server: the first pipe instance is created now (an error means the
/// name is taken or unusable: no control channel, and the caller logs
/// it); connections are accepted on a thread of their own.
pub fn serve(handler: Arc<dyn Handler>) -> std::io::Result<()> {
    let user = own_user()?;
    let sid = user.sid_string()?;
    let name = wide(&format!(r"\\.\pipe\daal-{sid}"));
    let dacl = Dacl::for_user(&sid)?;
    let first = create_instance(&name, &dacl, true)?;
    let limits = Arc::new(Limits::default());
    let _ = std::thread::Builder::new().name("daal-ipc-accept".into()).spawn(move || {
        // One instance always waits for a client, and the next one is made
        // BEFORE a connected one is handed off: the name is never released,
        // so no other process can take it over in a gap.
        let mut inst = first;
        let mut failures = 0u32;
        loop {
            // SAFETY: our pipe instance; blocks until a client connects.
            let ok = unsafe { ConnectNamedPipe(inst.0, std::ptr::null_mut()) };
            // SAFETY: right after the call.
            if ok == 0 && unsafe { GetLastError() } != ERROR_PIPE_CONNECTED {
                // A client that came and went (ERROR_NO_DATA) or another
                // error: reset this same instance and wait again.
                // SAFETY: our server end.
                unsafe { DisconnectNamedPipe(inst.0) };
                failures = failures.saturating_add(1);
                if failures > 3 {
                    std::thread::sleep(Duration::from_millis(100));
                }
                continue;
            }
            failures = 0;
            let next = next_instance(&name, &dacl);
            super::spawn_conn(Pipe { h: inst, server: true }, handler.clone(), limits.clone());
            inst = match next {
                Some(n) => n,
                // Every try failed: the connected instance was handed off
                // anyway (its client must not wait forever); keep trying.
                None => loop {
                    if let Some(n) = next_instance(&name, &dacl) {
                        break n;
                    }
                },
            };
        }
    });
    Ok(())
}

/// The next pipe instance of our name, tried for about 5 s.
fn next_instance(name: &[u16], dacl: &Dacl) -> Option<Owned> {
    for _ in 0..5 {
        match create_instance(name, dacl, false) {
            Ok(i) => return Some(i),
            Err(e) => {
                log::warn!("ipc: no new pipe instance: {}", e.raw_os_error().unwrap_or(0));
                std::thread::sleep(Duration::from_secs(1));
            }
        }
    }
    None
}

/// The server process runs as this same user.
fn server_is_us(pipe: Handle, me: &TokenUser) -> bool {
    let mut pid: u32 = 0;
    // SAFETY: our client handle; `pid` receives the server's id.
    if unsafe { GetNamedPipeServerProcessId(pipe, &mut pid) } == 0 {
        return false;
    }
    // SAFETY: opened with query rights only, closed by `Owned`.
    let proc_h = Owned(unsafe { OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid) });
    if proc_h.0.is_null() {
        return false;
    }
    let Ok(them) = TokenUser::of_process(proc_h.0) else { return false };
    // SAFETY: two valid SIDs inside live buffers.
    unsafe { EqualSid(me.sid(), them.sid()) != 0 }
}

/// Connect to this user's Daal, trying for up to `retry_for` while it
/// starts, and check the server before anything is sent.
pub fn connect(retry_for: Duration) -> Result<Pipe, ClientError> {
    let me = own_user().map_err(ClientError::Io)?;
    let name = wide(&format!(r"\\.\pipe\daal-{}", me.sid_string().map_err(ClientError::Io)?));
    let end = Instant::now() + retry_for;
    loop {
        // SAFETY: a NUL-terminated name; the handle is owned below.
        let h = unsafe {
            CreateFileW(
                name.as_ptr(),
                GENERIC_READ | GENERIC_WRITE,
                0,
                std::ptr::null_mut(),
                OPEN_EXISTING,
                SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION,
                std::ptr::null_mut(),
            )
        };
        if h != INVALID_HANDLE_VALUE {
            let pipe = Pipe { h: Owned(h), server: false };
            if !server_is_us(pipe.h.0, &me) {
                return Err(ClientError::Refused);
            }
            return Ok(pipe);
        }
        // SAFETY: right after the failing call.
        let e = unsafe { GetLastError() };
        if Instant::now() >= end {
            return Err(if e == ERROR_FILE_NOT_FOUND || e == ERROR_PIPE_BUSY {
                ClientError::NotRunning
            } else {
                ClientError::Io(std::io::Error::from_raw_os_error(e as i32))
            });
        }
        if e == ERROR_PIPE_BUSY {
            // SAFETY: a NUL-terminated name.
            unsafe { WaitNamedPipeW(name.as_ptr(), 500) };
        } else {
            std::thread::sleep(Duration::from_millis(100));
        }
    }
}

/// Let the first instance bring its window to the front when a second
/// start asks it to (a process that is not in the foreground may not
/// steal it otherwise).
pub fn allow_foreground() {
    // SAFETY: no pointers.
    unsafe { AllowSetForegroundWindow(ASFW_ANY) };
}
