package org.daal.desktop.vpn

import org.daal.desktop.vpn.StartSequence.Origin
import org.daal.desktop.vpn.StayOn.Act
import org.daal.desktop.vpn.StayOn.Stop
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** F17 plan B: when the wish to be connected is kept, and what acts on it. */
class StayOnTest {

  @Test
  fun aPersonOrTheSystemStartingSetsTheFlagARestoreLeavesIt() {
    for (wanted in listOf(true, false)) {
      assertTrue(StayOn.afterStart(Origin.PERSON, wanted))
      assertTrue(StayOn.afterStart(Origin.SYSTEM, wanted))
      assertEquals(wanted, StayOn.afterStart(Origin.RESTORE, wanted))
    }
  }

  @Test
  fun disconnectAndRevokeClearTheFlagAKillDoesNot() {
    for (wanted in listOf(true, false)) {
      assertFalse(StayOn.afterStop(Stop.PERSON, wanted))
      assertFalse(StayOn.afterStop(Stop.REVOKE, wanted))
      assertEquals(wanted, StayOn.afterStop(Stop.DESTROY, wanted))
    }
  }

  @Test
  fun theVerdictsAfterWhichSearchingCannotHelp() {
    for (v in listOf("no_routes", "all_need_new_file", "all_expired_or_revoked", "none_usable", "no_data_plane")) {
      assertTrue(v, StayOn.givesUp(v))
    }
    for (v in listOf("network_down", "relay_unreachable", "all_failed", "all_cooling_down", "udp_blocked_here",
      "name_blocked", "address_blocked", "cancelled", "looking_for_address", "auto_unavailable", "store_unreadable", "", "something_new")) {
      assertFalse(v, StayOn.givesUp(v))
    }
  }

  @Test
  fun aStartThatEndsWithNothingConnected() {
    // A person saw it fail: nothing takes the phone over later.
    assertFalse(StayOn.afterDown(Origin.PERSON, "all_failed", true))
    assertFalse(StayOn.afterDown(Origin.PERSON, null, true))
    // Unattended: a verdict that cannot pass ends the wish...
    assertFalse(StayOn.afterDown(Origin.RESTORE, "no_routes", true))
    assertFalse(StayOn.afterDown(Origin.SYSTEM, "all_need_new_file", true))
    // ...an engine that could not be asked does not: the next job tries.
    assertTrue(StayOn.afterDown(Origin.RESTORE, null, true))
    assertTrue(StayOn.afterDown(Origin.SYSTEM, "network_down", true))
    assertFalse(StayOn.afterDown(Origin.RESTORE, null, false))
  }

  @Test
  fun theOffNoteAfterAnUnwatchedStartComesOnce() {
    assertTrue(StayOn.noteAfterDown(Origin.RESTORE, wantedBefore = true, wantedAfter = false, noted = false))
    assertTrue(StayOn.noteAfterDown(Origin.SYSTEM, wantedBefore = true, wantedAfter = false, noted = false))
    assertFalse("only once", StayOn.noteAfterDown(Origin.RESTORE, true, false, noted = true))
    assertFalse("the person saw it", StayOn.noteAfterDown(Origin.PERSON, true, false, false))
    assertFalse("still wanted: the job tries again", StayOn.noteAfterDown(Origin.RESTORE, true, true, false))
    assertFalse("nothing was wanted", StayOn.noteAfterDown(Origin.RESTORE, false, false, false))
  }

  @Test
  fun theWatchdogTruthTable() {
    for (running in listOf(true, false)) for (consent in listOf(true, false)) for (noted in listOf(true, false)) {
      assertEquals(Act.CANCEL, StayOn.watchdog(wanted = false, running = running, consent = consent, noted = noted))
      assertEquals(Act.NOTHING, StayOn.watchdog(wanted = true, running = true, consent = consent, noted = noted))
    }
    assertEquals(Act.NOTIFY, StayOn.watchdog(wanted = true, running = false, consent = false, noted = false))
    assertEquals(Act.NOTHING, StayOn.watchdog(wanted = true, running = false, consent = false, noted = true))
    assertEquals(Act.START, StayOn.watchdog(wanted = true, running = false, consent = true, noted = false))
    assertEquals(Act.START, StayOn.watchdog(wanted = true, running = false, consent = true, noted = true))
  }

  @Test
  fun aRefusedStartIsToldOnce() {
    assertEquals(Act.NOTIFY, StayOn.afterStartRefused(noted = false))
    assertEquals(Act.NOTHING, StayOn.afterStartRefused(noted = true))
  }

  @Test
  fun theOffNotesTapConnectsOnlyWhenThatCanWork() {
    // Android refused a background start and the VPN permission holds.
    assertEquals(StayOn.Tap.CONNECT, StayOn.offTap(consent = true, startRefused = true))
    // No permission: a start would fail without asking for it.
    assertEquals(StayOn.Tap.OPEN_APP, StayOn.offTap(consent = false, startRefused = false))
    assertEquals(StayOn.Tap.OPEN_APP, StayOn.offTap(consent = false, startRefused = true))
    // A verdict that cannot pass: a start would fail the same way.
    assertEquals(StayOn.Tap.OPEN_APP, StayOn.offTap(consent = true, startRefused = false))
  }

  @Test
  fun bootCodes() {
    assertEquals(StayOn.Boot.READY, StayOn.bootFromCode(0))
    assertEquals(StayOn.Boot.NOT_STARTED, StayOn.bootFromCode(1))
    assertEquals(StayOn.Boot.UNAVAILABLE, StayOn.bootFromCode(-1))
    assertEquals(StayOn.Boot.UNAVAILABLE, StayOn.bootFromCode(2))
  }

  @Test
  fun aTunIsHeldOnlyWhileItsDescriptorIsTheOneBuilt() {
    val built = TunCheck.Stamp(dev = 5, ino = 42, rdev = 2760)
    assertTrue(TunCheck.stillHeld(true, built, built.copy()))
    assertFalse("closed", TunCheck.stillHeld(true, built, null))
    assertFalse("the number now names another file", TunCheck.stillHeld(true, built, built.copy(ino = 43)))
    assertFalse("not held at all", TunCheck.stillHeld(false, built, built))
    assertTrue("no stamp taken at build: the flag decides", TunCheck.stillHeld(true, null, null))
    assertFalse(TunCheck.stillHeld(false, null, null))
  }
}
