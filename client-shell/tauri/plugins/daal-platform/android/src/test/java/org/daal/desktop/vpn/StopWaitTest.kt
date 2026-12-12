package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class StopWaitTest {
  private var clock = 0L

  /** A wait whose "sleep" advances the clock and runs [onSleep]. */
  private fun waiter(onSleep: (Int) -> Unit = {}): StopWait {
    var naps = 0
    lateinit var w: StopWait
    w = StopWait(now = { clock }, sleep = { ms -> clock += ms; onSleep(++naps) })
    return w
  }

  @Test
  fun waitsUntilTheTeardownOfThisStopHasRun() {
    lateinit var w: StopWait
    w = StopWait(now = { clock }, sleep = { ms ->
      clock += ms
      // The control thread finishes the teardown after 3 naps.
      if (clock == 75L) w.done()
    })
    val ticket = w.ticket()
    w.queued() // ACTION_STOP reached requestStop
    assertTrue(w.await(ticket, timeoutMs = 4_000, pollMs = 25))
    assertEquals(75L, clock)
  }

  @Test
  fun anOlderTeardownFinishingIsNotThisStop() {
    val w = waiter()
    w.queued() // an older stop, still queued
    val ticket = w.ticket()
    w.queued() // this stop
    w.done() // the older one finished: this one has not
    assertFalse(w.await(ticket, timeoutMs = 100, pollMs = 25))
    w.done()
    assertTrue(w.await(ticket, timeoutMs = 100, pollMs = 25))
  }

  @Test
  fun aTeardownThatNeverComesEndsAtTheLimit() {
    val w = waiter()
    val ticket = w.ticket()
    w.queued()
    clock = 0
    assertFalse(w.await(ticket, timeoutMs = 4_000, pollMs = 25))
    assertEquals(4_000L, clock)
  }

  @Test
  fun aStopQueuedAfterMineIsWaitedForToo() {
    lateinit var w: StopWait
    w = StopWait(now = { clock }, sleep = { ms ->
      clock += ms
      if (clock == 25L) w.done() // mine
      if (clock == 50L) w.done() // a second stop (onDestroy) queued behind it
    })
    val ticket = w.ticket()
    w.queued()
    w.queued()
    assertTrue(w.await(ticket, timeoutMs = 1_000, pollMs = 25))
    assertEquals(50L, clock)
  }
}
