package org.daal.desktop.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class LastExitTest {
  private val pkg = "org.daal.desktop"

  @Test
  fun takesTheAppsOwnRecordNotTheSandboxThatDiedAfterIt() {
    // As on the Sony (walk 2026-12-13): the WebView renderer's record is
    // newest (OTHER, 58 ms later), the app's Force stop second.
    val records = listOf(
      LastExit.Record("com.google.android.webview:sandboxed_process0:org.chromium.content.app.SandboxedProcessService0:0", 13, 0, 1_058L),
      LastExit.Record(pkg, 10, 0, 1_000L),
      LastExit.Record(pkg, 5, 6, 500L),
    )
    val e = LastExit.of(records, pkg)!!
    assertEquals(10, e.reason)
    assertEquals("user_requested", LastExit.word(e.reason))
    assertEquals(1_000L, e.timestamp)
  }

  @Test
  fun newestOfTheAppsRecordsWhateverTheOrder() {
    val records = listOf(
      LastExit.Record(pkg, 5, 6, 500L),
      LastExit.Record(pkg, 14, 0, 900L),
      LastExit.Record("$pkg:other", 4, 0, 950L),
    )
    assertEquals(14, LastExit.of(records, pkg)!!.reason)
  }

  @Test
  fun noRecordOfTheAppIsUnknownNeverTheSandboxs() {
    val records = listOf(
      LastExit.Record("com.google.android.webview:sandboxed_process0", 13, 0, 1_058L),
      LastExit.Record("$pkg:remote", 4, 0, 1_000L),
      LastExit.Record(null, 4, 0, 900L),
    )
    assertNull(LastExit.of(records, pkg))
    assertNull(LastExit.of(emptyList(), pkg))
  }

  @Test
  fun words() {
    assertEquals("crash_native", LastExit.word(5))
    assertEquals("other", LastExit.word(13))
    assertEquals("package_updated", LastExit.word(16))
    assertEquals("unknown", LastExit.word(0))
    assertEquals("unknown", LastExit.word(99))
  }
}
