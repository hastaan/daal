package org.daal.desktop.vpn

/**
 * Which of Android's exit records is Daal's own last exit, for the field
 * test's `process_start.exit` (specs/field-test-v1.md §11.3). Pure
 * Kotlin: tested on a plain JVM (LastExitTest).
 *
 * `ActivityManager.getHistoricalProcessExitReasons(pkg, 0, n)` lists the
 * records of every process that ran under the package, newest first: the
 * app's own process, and also WebView's sandboxed renderer, which dies a
 * moment AFTER the app ("isolated not needed", reason OTHER). Taking the
 * newest record (field-test walk 2026-12-13) reported the renderer's
 * reason on every restart, so a Force stop came out as "other". Only a
 * record whose process name is the package name is the app's.
 */
object LastExit {

  /** How many records to ask Android for. */
  const val ASK = 16

  /** One ApplicationExitInfo, the fields the event uses. */
  data class Record(val processName: String?, val reason: Int, val status: Int, val timestamp: Long)

  /**
   * The newest record of the app's own process ([pkg]: no `:` suffix, no
   * sandbox or isolated process); null when there is none.
   */
  fun of(records: List<Record>, pkg: String): Record? {
    var best: Record? = null
    for (r in records) {
      if (r.processName != pkg) continue
      if (best == null || r.timestamp > best.timestamp) best = r
    }
    return best
  }

  /** ApplicationExitInfo.REASON_* as the event's word (by value: some are newer than API 30). */
  fun word(reason: Int): String = when (reason) {
    1 -> "exit_self"
    2 -> "signaled"
    3 -> "low_memory"
    4 -> "crash"
    5 -> "crash_native"
    6 -> "anr"
    7 -> "init_failure"
    8 -> "permission_change"
    9 -> "excessive_resource"
    10 -> "user_requested"
    11 -> "user_stopped"
    12 -> "dependency_died"
    13 -> "other"
    14 -> "freezer"
    15 -> "package_state_change"
    16 -> "package_updated"
    else -> "unknown"
  }
}
