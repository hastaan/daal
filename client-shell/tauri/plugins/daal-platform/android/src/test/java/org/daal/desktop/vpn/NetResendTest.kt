package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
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

  // pick: networks are names here; usable and validated are sets.
  private fun pick(watched: String?, active: String?, all: List<String>, usable: Set<String>, validated: Set<String>) =
    NetResend.pick(watched, active, all, { it in usable }, { it in validated })

  @Test
  fun theWatchedNetworkFirstWhileUsable() {
    assertEquals("cell", pick("cell", "wifi", listOf("wifi", "cell"), setOf("wifi", "cell"), setOf("wifi", "cell")))
  }

  @Test
  fun nothingWatchedTakesTheDefaultNotAnotherNetworkStillUp() {
    // VPN off (nothing watched), on Wi-Fi, mobile data held up and
    // listed first: the Wi-Fi is the one in use.
    assertEquals("wifi", pick(null, "wifi", listOf("cell", "wifi"), setOf("cell", "wifi"), setOf("cell", "wifi")))
  }

  @Test
  fun aWatchedNetworkThatIsGoneOrAVpnDefaultFallsBackToTheBestValidated() {
    // "vpn" is the default while the tunnel is up: not usable.
    assertEquals("wifi", pick("old", "vpn", listOf("cell", "wifi"), setOf("cell", "wifi"), setOf("wifi")))
    assertNull(pick(null, null, listOf("x"), emptySet(), emptySet()))
  }
}
