package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class StartResendTest {
  private val body = """{"kind":"process_start","sdk":30}"""
  private val again = """{"kind":"process_start","sdk":30,"resent":true}"""

  @Test
  fun theFirstSendIsDueUntilAnswered() {
    val s = StartResend()
    assertFalse(s.built)
    assertNull(s.due())
    s.built(body, again)
    assertTrue(s.built)
    assertEquals(body, s.due())
    s.answered(-1) // the engine not up: still due
    assertEquals(body, s.due())
    s.answered(0)
    assertNull(s.due())
  }

  @Test
  fun ignoredWhileOffIsSentAgainWhenTestModeComesOn() {
    // Field finding 2026-12-15: off at process start, on later.
    val s = StartResend()
    s.built(body, again)
    s.answered(1) // ignored: test mode off
    assertNull(s.due()) // not sent again at every settle
    assertEquals(again, s.turnedOn())
  }

  @Test
  fun everyNewSessionGetsTheDeviceFacts() {
    val s = StartResend()
    s.built(body, again)
    s.answered(0) // recorded in the first session
    assertEquals(again, s.turnedOn())
    assertEquals(again, s.turnedOn()) // off, then on again: a new session
  }

  @Test
  fun notSentAgainBeforeTheFirstSend() {
    // The first status read already says "on": the first send covers it.
    val s = StartResend()
    s.built(body, again)
    assertNull(s.turnedOn())
    s.answered(-1)
    assertNull(s.turnedOn())
  }

  @Test
  fun builtOnceAndClearedForGood() {
    val s = StartResend()
    s.built(body, again)
    s.built("""{"kind":"process_start","sdk":31}""", null)
    assertEquals(body, s.due())
    s.answered(1)
    s.clear()
    assertNull(s.due())
    assertNull(s.turnedOn())
  }

  @Test
  fun noCopyNoResend() {
    val s = StartResend()
    s.built(body, null)
    s.answered(1)
    assertNull(s.turnedOn())
  }
}
