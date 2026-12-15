package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SavedNameTest {
  @Test
  fun theStoredNameWinsWhenThereIsOne() {
    val asked = "daal-backup-2026-11-19-1030.daalbackup"
    assertEquals(
      "daal-backup-2026-11-19-1030 (1).daalbackup",
      savedName(asked, "daal-backup-2026-11-19-1030 (1).daalbackup"),
    )
    assertEquals(asked, savedName(asked, asked))
  }

  @Test
  fun noStoredNameMeansTheOneAskedFor() {
    val asked = "x.sbp"
    assertEquals(asked, savedName(asked, null))
    assertEquals(asked, savedName(asked, ""))
    assertEquals(asked, savedName(asked, "   "))
    assertEquals(asked, savedName(asked, "a/b.sbp"))
  }

  @Test
  fun aFreeNameIsKept() {
    assertEquals("x.daalbackup", freeName("x.daalbackup") { false })
  }

  @Test
  fun aTakenNameGetsTheNextNumberBeforeTheExtension() {
    val there = setOf("x.daalbackup", "x (1).daalbackup", "x (3).daalbackup")
    assertEquals("x (2).daalbackup", freeName("x.daalbackup") { it in there })
    val dotted = setOf("daal-backup-2026.12.15.sbpx")
    assertEquals("daal-backup-2026.12.15 (1).sbpx", freeName("daal-backup-2026.12.15.sbpx") { it in dotted })
  }

  @Test
  fun aNameWithoutExtensionOrStartingWithADot() {
    assertEquals("notes (1)", freeName("notes") { it == "notes" })
    assertEquals(".daalkey (1)", freeName(".daalkey") { it == ".daalkey" })
  }

  @Test
  fun noNameWhenEveryNumberIsTakenOrTheNameIsNotPlain() {
    assertNull(freeName("x.sbp", limit = 3) { true })
    assertNull(freeName("a/b.sbp") { false })
    assertNull(freeName("..") { false })
    assertNull(freeName("") { false })
    assertNull(freeName("x\u0000.sbp") { false })
  }
}
