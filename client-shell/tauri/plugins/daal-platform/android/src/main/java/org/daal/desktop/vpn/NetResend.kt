package org.daal.desktop.vpn

/**
 * When the field test's `net` event (specs/field-test-v1.md §11.3) is
 * sent. Pure Kotlin: tested on a plain JVM (NetResendTest). One thread
 * (FieldTestFacts' worker) uses it.
 *
 * The same facts are sent once; but the engine's test session can be new
 * and hold no phone facts while the network has not changed (field-test
 * walk 2026-12-13: Networks rows with no DNS and Private DNS "unknown"):
 *  - test mode came on in a running process (a file import, a refresh):
 *    [status] says so and forgets what was sent;
 *  - the engine was started again: the caller [forget]s.
 * Only an answer of 0 (recorded) counts as sent; 1 (ignored, test mode
 * off or between sessions) and -1 (refused, not up) do not.
 */
class NetResend {
  private var last: String? = null
  private var wasOn = false

  /**
   * The engine's status was read. True when test mode has just come on
   * (it was off, or not known yet): the facts are to be sent again.
   */
  fun status(on: Boolean): Boolean {
    val turnedOn = on && !wasOn
    wasOn = on
    if (turnedOn) last = null
    return turnedOn
  }

  /** Send the next facts even when they are the same as the last. */
  fun forget() {
    last = null
  }

  /** Whether [json] is to be sent. */
  fun wanted(json: String): Boolean = json != last

  /** The engine answered [rc] to [json]. */
  fun answered(json: String, rc: Int) {
    if (rc == 0) last = json
  }
}
