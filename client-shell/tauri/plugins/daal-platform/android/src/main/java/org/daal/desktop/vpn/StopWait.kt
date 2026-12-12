package org.daal.desktop.vpn

import java.util.concurrent.atomic.AtomicInteger

/**
 * "Has the engine teardown of my stop run?" (PANIC-WIPE-CRASH, walk
 * 2026-12-12). Pure Kotlin: tested on a plain JVM (StopWaitTest).
 *
 * The page's Disconnect before a panic wipe used to come back as soon as
 * ACTION_STOP was sent. The service's teardown (set_tunnel_refresh,
 * clear_route, clear_tun_fd on the control thread) then ran while the
 * wipe was shutting the engine down, and took the process down mid-wipe.
 *
 * Every stop is counted when it is queued and when its teardown has run;
 * the control thread runs them in order. A caller reads [ticket] before
 * it sends ACTION_STOP and [await]s: done once a stop asked after the
 * ticket has had its teardown and none is still queued, or when the time
 * is up.
 */
class StopWait(
  private val now: () -> Long,
  private val sleep: (Long) -> Unit,
) {
  private val queued = AtomicInteger(0)
  private val done = AtomicInteger(0)

  /** A stop's teardown was queued on the control thread. */
  fun queued() {
    queued.incrementAndGet()
  }

  /** That teardown has run (whatever it answered). */
  fun done() {
    done.incrementAndGet()
  }

  /** Read before ACTION_STOP is sent. */
  fun ticket(): Int = queued.get()

  /** True once settled for [ticket]; false when [timeoutMs] ran out. */
  fun await(ticket: Int, timeoutMs: Long, pollMs: Long): Boolean {
    val deadline = now() + timeoutMs
    while (true) {
      val d = done.get()
      if (d > ticket && d >= queued.get()) return true
      if (now() >= deadline) return false
      try {
        sleep(pollMs)
      } catch (_: InterruptedException) {
        return false
      }
    }
  }
}
