package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ConsentVerdictTest {
  @Test
  fun theScreenClosingUnseenIsAnotherVpn() {
    // Field 2026-12-15: Psiphon always-on, the screen back at once.
    val v = ConsentVerdict.judge(180, otherVpnUp = null, alwaysOnOther = null)
    assertTrue(v.blocked)
    assertEquals("consent_blocked_other_vpn", v.code)
    assertEquals("consent_blocked", v.what)
    assertEquals("fast_return", v.why)
    assertTrue(ConsentVerdict.judge(0, false, null).blocked)
    assertTrue(ConsentVerdict.judge(ConsentVerdict.FAST_MS - 1, false, false).blocked)
  }

  @Test
  fun aPersonWhoReadTheScreenSaidNo() {
    val v = ConsentVerdict.judge(4_000, otherVpnUp = false, alwaysOnOther = null)
    assertFalse(v.blocked)
    assertEquals("consent_denied", v.code)
    assertEquals("consent_denied", v.what)
    assertEquals("person", v.why)
    assertFalse(ConsentVerdict.judge(ConsentVerdict.FAST_MS, null, null).blocked)
    // Not known how long: the person's answer, unless the setting says.
    assertFalse(ConsentVerdict.judge(-1, true, null).blocked)
  }

  @Test
  fun anotherVpnUpWidensTheWindow() {
    assertEquals("other_vpn_quick", ConsentVerdict.judge(1_800, true, null).why)
    assertFalse(ConsentVerdict.judge(1_800, false, null).blocked)
    assertFalse(ConsentVerdict.judge(ConsentVerdict.QUICK_WITH_VPN_MS, true, null).blocked)
    // A person's quick Cancel with another (not always-on) VPN up.
    assertFalse(ConsentVerdict.judge(2_500, true, null).blocked)
  }

  @Test
  fun theSettingNamingAnotherAppWinsWhateverTheTime() {
    val v = ConsentVerdict.judge(9_000, false, alwaysOnOther = true)
    assertTrue(v.blocked)
    assertEquals("always_on_other", v.why)
    assertTrue(ConsentVerdict.judge(-1, null, true).blocked)
  }

  @Test
  fun theSettingRead() {
    val me = "org.daal.desktop"
    assertNull(ConsentVerdict.alwaysOnOther(null, readOk = false, ownPackage = me))
    assertEquals(false, ConsentVerdict.alwaysOnOther(null, true, me))
    assertEquals(false, ConsentVerdict.alwaysOnOther(" ", true, me))
    assertEquals(false, ConsentVerdict.alwaysOnOther(me, true, me))
    assertEquals(true, ConsentVerdict.alwaysOnOther("com.psiphon3.subscription", true, me))
  }

  @Test
  fun whoseVpnNetwork() {
    val me = 10_123
    assertFalse(ConsentVerdict.isOtherVpn(me, me, 34, daalRunning = true))
    assertTrue(ConsentVerdict.isOtherVpn(10_200, me, 29, daalRunning = true))
    // No owner named: Android 12+ names it to the owner, so not ours.
    assertTrue(ConsentVerdict.isOtherVpn(-1, me, 33, daalRunning = true))
    // Older: ours if our service is up, else another app's.
    assertFalse(ConsentVerdict.isOtherVpn(-1, me, 28, daalRunning = true))
    assertTrue(ConsentVerdict.isOtherVpn(-1, me, 28, daalRunning = false))
  }
}
