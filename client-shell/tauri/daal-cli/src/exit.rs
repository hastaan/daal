//! The exit codes of the command (desktop packaging spec M2.2 table).

pub const OK: i32 = 0;
/// An error; `status --check`: not connected.
pub const ERROR: i32 = 1;
pub const NO: i32 = 1;
/// Not a command line of ours.
pub const USAGE: i32 = 2;
/// Daal is not running (and was not started).
pub const NOT_RUNNING: i32 = 3;
/// `connect`: nothing carried.
pub const NOT_CARRIED: i32 = 4;
/// `import`: a first-seen sender; a person decides (`daal trust`).
pub const DECIDE: i32 = 5;
/// `import` / `trust`: refused, for a closed reason.
pub const REFUSED: i32 = 6;
/// `run`: Daal already runs.
pub const ALREADY: i32 = 7;
/// `open` (and a window start) while `daal run` runs: no window.
pub const HEADLESS: i32 = 8;
/// `quit`: publisher work in flight.
pub const BUSY: i32 = 9;
/// `import` while the window app runs: the file went to its page.
pub const HANDED: i32 = 10;
