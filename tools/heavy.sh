#!/usr/bin/env bash
# heavy.sh: run one heavy job at a time on this machine.
#
# Why it exists. The laptop this project is built on has 14 GB of memory.
# It froze twice when several builds ran side by side, and a leftover Gradle
# daemon once got it killed for running out of memory. So every heavy job
# (a compile, a test run, a rig run, an Android build) goes through this
# script. It takes one lock; a second heavy job waits for the first to end.
#
# Usage:
#   tools/heavy.sh <command> [args...]   wait for the lock, then run the command
#   tools/heavy.sh --wait-max SECONDS <command> [args...]
#                                        wait at most SECONDS; if the lock is
#                                        still held then, exit 75 and run nothing
#   tools/heavy.sh --status              say whether the lock is held, and by what
#   tools/heavy.sh --help                print this text
#
# What it does:
#   - Takes an exclusive lock with flock (a file lock the kernel drops the
#     moment the holder exits, so a crash never leaves it stuck). The lock
#     file lives in the repository's .git directory, found with
#     `git rev-parse --git-common-dir`, so every worktree of this checkout
#     shares it and clearing /tmp does not lose it. Outside a git checkout
#     it falls back to .heavy.lock at the repository root. Paths are taken
#     with symlinks resolved, so a checkout reached through a link finds the
#     same lock.
#   - Prints one line to stderr if it has to wait, and one when it starts.
#   - Runs the command at a lower priority (nice -n 10) and exits with the
#     command's exit code.
#   - Sets gentle defaults, only where the caller has not set its own:
#       GOMAXPROCS=6                    Go uses at most 6 cores
#       GOFLAGS gains -p=3              go build/test runs at most 3 packages at once
#                                       (added to any other flags already there)
#       CARGO_BUILD_JOBS=6              cargo runs at most 6 compilers at once
#       GRADLE_OPTS gains -Dorg.gradle.workers.max=4
#   - Nested use does not deadlock. The lock file names the process that
#     holds it. If a heavy.sh finds the lock held by one of its own parent
#     processes (walking up through /proc), it runs its command straight
#     away instead of waiting for itself. A process left behind by a job
#     that has ended is no longer below the holder, so it waits like any
#     other caller.
#   - The command does not inherit the lock. A daemon it leaves behind (a
#     Gradle daemon, say) cannot keep the lock held after the job ends.
#   - Every process of the job carries one environment mark,
#     DAAL_HEAVY_JOB. If this script is told to stop (TERM, INT, HUP), it
#     sends TERM to every process that carries the mark, children and
#     grandchildren alike, and keeps the lock until none is left. After 20
#     seconds it sends KILL to what remains. (A process that clears its
#     own environment loses the mark; nothing in this project does that.)
#   - Ctrl-C at a terminal reaches the whole job. A script normally starts
#     a background command with the interrupt signal switched off; this
#     one switches it back on for the command.
#
# Long waits. A full rig run takes more than 20 minutes. A caller that is
# itself stopped after some minutes (an agent's command, say) should either
# start its heavy job in the background and read the result when it ends,
# or pass --wait-max, so that "never started" (75) is told apart from
# "the job failed".
#
# Exit status: the command's own; 2 for a usage error; 75 when --wait-max
# ran out before the lock came free; for --status, 0 when the lock is free
# and 1 when it is held.
set -euo pipefail

me="heavy"
# pwd -P: resolve symlinks, so two paths to one checkout give one lock.
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
repo_root="$(cd "$here/.." && pwd -P)"

usage() { sed -n '2,/^set /{/^#/p}' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; }

# ---- where the lock lives -------------------------------------------------
lock_file() {
  local gd
  if gd="$(git -C "$repo_root" rev-parse --git-common-dir 2>/dev/null)" && [[ -n "$gd" ]]; then
    # Older git prints a path relative to the directory it ran in.
    case "$gd" in /*) ;; *) gd="$repo_root/$gd" ;; esac
    if [[ -d "$gd" ]]; then
      printf '%s/daal-heavy.lock\n' "$(cd "$gd" && pwd -P)"
      return
    fi
  fi
  printf '%s/.heavy.lock\n' "$repo_root"
}
lock="$(lock_file)"

command -v flock >/dev/null 2>&1 || { echo "$me: flock is not installed (util-linux); cannot keep heavy jobs apart" >&2; exit 2; }

holder() { # what the lock file says about its last holder
  local who
  who="$(head -n 1 "$lock" 2>/dev/null || true)"
  printf '%s\n' "${who:-unknown}"
}

holder_pid() { # the pid on the holder line ("pid N since ..."), or nothing
  local first rest
  read -r first rest <"$lock" 2>/dev/null || return 0
  [[ "$first" == "pid" ]] || return 0
  rest="${rest%% *}"
  [[ "$rest" =~ ^[0-9]+$ ]] && printf '%s\n' "$rest"
  return 0
}

parent_of() { # the parent pid of $1, read from /proc
  local stat
  stat="$(cat "/proc/$1/stat" 2>/dev/null)" || return 1
  # The program name (field 2) may hold spaces; the fields after its
  # closing bracket are: state, parent pid, ...
  stat="${stat##*) }"
  set -- $stat
  printf '%s\n' "$2"
}

holder_is_my_ancestor() { # true when a parent process of this one holds the lock
  local hp p
  hp="$(holder_pid)"
  [[ -n "$hp" ]] || return 1
  kill -0 "$hp" 2>/dev/null || return 1
  p="$(parent_of $$)" || return 1
  while [[ -n "$p" && "$p" -gt 1 ]]; do
    [[ "$p" == "$hp" ]] && return 0
    p="$(parent_of "$p")" || return 1
  done
  return 1
}

# ---- arguments ------------------------------------------------------------
wait_max=""
case "${1:-}" in
  "") echo "$me: no command given (see --help)" >&2; exit 2 ;;
  -h|--help) usage; exit 0 ;;
  --status)
    exec 9>>"$lock"
    if flock -n 9; then
      echo "$me: free ($lock)"
      exit 0
    fi
    echo "$me: held by $(holder) ($lock)"
    exit 1
    ;;
  --wait-max)
    wait_max="${2:-}"
    [[ "$wait_max" =~ ^[0-9]+$ ]] || { echo "$me: --wait-max wants a whole number of seconds (got '$wait_max')" >&2; exit 2; }
    shift 2
    ;;
esac
if [[ "${1:-}" == "--" ]]; then shift; fi
[[ $# -gt 0 ]] || { echo "$me: no command given (see --help)" >&2; exit 2; }

# ---- safe defaults, only where the caller set nothing ---------------------
export GOMAXPROCS="${GOMAXPROCS:-6}"
case " ${GOFLAGS:-} " in
  *" -p="*|*" -p "*) ;;   # the caller chose a package count; keep it
  *) export GOFLAGS="${GOFLAGS:+$GOFLAGS }-p=3" ;;
esac
export CARGO_BUILD_JOBS="${CARGO_BUILD_JOBS:-6}"
case "${GRADLE_OPTS:-}" in
  *org.gradle.workers.max*) ;;
  *) export GRADLE_OPTS="${GRADLE_OPTS:+$GRADLE_OPTS }-Dorg.gradle.workers.max=4" ;;
esac

# ---- take the lock, unless a parent process already holds it ---------------
# Append mode: opening the file must not wipe the holder line --status reads.
exec 9>>"$lock"
if ! flock -n 9; then
  if holder_is_my_ancestor; then
    # Nested: the job this command is part of holds the lock already.
    exec 9>&-
    exec "$@"
  fi
  echo "$me: $(date '+%H:%M:%S') waiting: the lock is held by $(holder)" >&2
  if [[ -n "$wait_max" ]]; then
    flock -w "$wait_max" 9 || {
      echo "$me: $(date '+%H:%M:%S') gave up after ${wait_max}s; the lock is held by $(holder). Nothing was run." >&2
      exit 75
    }
  else
    flock 9
  fi
fi
# The holder line. Rewriting the file does not touch the lock: flock locks
# the file itself, not its contents.
printf 'pid %s since %s: %s\n' "$$" "$(date '+%Y-%m-%d %H:%M:%S')" "$*" >"$lock"
echo "$me: $(date '+%H:%M:%S') start: $*" >&2

# Kept for anyone who reads it; the nested check above no longer needs it.
export DAAL_HEAVY_LOCK_HELD="$lock"
# The mark every process of this job inherits (see the header). It is set
# only in the command's own environment below, not in this script's, or the
# script's own helpers (grep, sleep) would carry it too.
job="$$.$(date +%s%N)"

job_pids() { # every live process that carries this job's mark, except this script
  local f pid
  # One grep over every process's environment; files it may not read (other
  # users' processes) and processes that end mid-scan are skipped.
  grep -lzxF "DAAL_HEAVY_JOB=$job" /proc/[0-9]*/environ 2>/dev/null | while IFS= read -r f; do
    pid="${f#/proc/}"; pid="${pid%/environ}"
    [[ "$pid" == "$$" ]] || printf '%s\n' "$pid"
  done || true
  return 0
}

# ---- run the command ------------------------------------------------------
# In the background so a signal to this script can be passed on, with the
# lock descriptor closed for the command (9>&-) and stdin kept (<&0; bash
# would otherwise give a background command /dev/null). A script starts a
# background command with INT and QUIT ignored, and every child inherits
# that; `trap - INT QUIT` in the subshell switches them back on, so Ctrl-C
# at a terminal stops the whole job.
child=""
stopping=""
stop() {
  stopping=1
  local pids
  pids="$(job_pids)"
  # shellcheck disable=SC2086 # one pid per word
  [[ -n "$pids" ]] && kill -TERM $pids 2>/dev/null
  return 0
}
trap stop TERM INT HUP
( trap - INT QUIT; export DAAL_HEAVY_JOB="$job"; exec nice -n 10 "$@" ) 9>&- <&0 &
child=$!

# wait also returns early when a trap fires: keep waiting while the command
# lives, unless this script was told to stop.
while kill -0 "$child" 2>/dev/null; do
  [[ -n "$stopping" ]] && break
  wait "$child" 2>/dev/null || true
done

# Told to stop: hold the lock until every process of the job is gone (the
# command itself included), so the next heavy job does not start beside
# what is left of this one.
if [[ -n "$stopping" ]]; then
  trap '' TERM INT HUP
  pids="$(job_pids)"
  if [[ -n "$pids" ]]; then
    echo "$me: $(date '+%H:%M:%S') stopping: waiting for what is left of the job to end" >&2
    # shellcheck disable=SC2086 # one pid per word
    kill -TERM $pids 2>/dev/null || true
  fi
  ticks=0
  while [[ -n "$pids" ]]; do
    sleep 0.5
    ticks=$(( ticks + 1 ))
    pids="$(job_pids)"
    if [[ -n "$pids" ]] && (( ticks % 40 == 0 )); then
      echo "$me: $(date '+%H:%M:%S') still running after $(( ticks / 2 ))s; sending KILL" >&2
      # shellcheck disable=SC2086
      kill -KILL $pids 2>/dev/null || true
    fi
  done
fi
# The command has ended; ask for its real exit code (bash remembers it).
rc=0
wait "$child" 2>/dev/null || rc=$?
exit "$rc"
