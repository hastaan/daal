package org.daal.desktop.vpn

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class NetResendTest {
  private val wifi = """{"kind":"net","type":"wifi"}"""

  @Test
  fun theSameFactsAreSentOnceWhenRecorded() {
    val n = NetResend()
    assertTrue(n.status(true))
    assertTrue(n.wanted(wifi))
    n.answered(wifi, 0)
    assertFalse(n.wanted(wifi))
    assertTrue(n.wanted("""{"kind":"net","type":"cellular"}"""))
  }

  @Test
  fun ignoredOrRefusedDoesNotCountAsSent() {
    val n = NetResend()
    n.status(true)
    n.answered(wifi, 1) // ignored: between sessions, or off
    assertTrue(n.wanted(wifi))
    n.answered(wifi, -1) // refused, or the engine not up
    assertTrue(n.wanted(wifi))
  }

  @Test
  fun testModeComingOnSendsTheSameFactsAgain() {
    val n = NetResend()
    assertTrue(n.status(true))
    n.answered(wifi, 0)
    assertFalse(n.status(true)) // still on: nothing new
    assertFalse(n.wanted(wifi))
    assertFalse(n.status(false))
    assertTrue(n.status(true)) // off, then on: a new session
    assertTrue(n.wanted(wifi))
  }

  @Test
  fun offIsNotATurnOn() {
    val n = NetResend()
    assertFalse(n.status(false))
    assertFalse(n.status(false))
  }

  @Test
  fun anEngineStartForgetsWhatWasSent() {
    val n = NetResend()
    n.status(true)
    n.answered(wifi, 0)
    n.forget()
    assertTrue(n.wanted(wifi))
  }
}
