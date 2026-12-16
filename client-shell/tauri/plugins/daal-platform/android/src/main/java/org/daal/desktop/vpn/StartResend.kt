package org.daal.desktop.vpn

/**
 * When the field test's `process_start` event (specs/field-test-v1.md
 * §11.3) is sent, and sent again. Pure Kotlin: tested on a plain JVM
 * (StartResendTest). One thread (FieldTestFacts' worker) uses it.
 *
 * The event is built once per process and sent once the engine is up,
 * test mode on or off. Field finding 2026-12-15: test mode came on after
 * the process had started; the engine had answered 1 (ignored, off) and
 * the report's device block was empty (maker and model blank, sdk 0).
 * So the body is kept for the whole process, and each time test mode
 * comes on after the first send was answered, it is sent again marked
 * `"resent": true`. The engine takes the device facts from that copy and
 * nothing else: no Life entry, no `restart` report (the process did not
 * start then).
 */
class StartResend {
  private var body: String? = null
  private var again: String? = null
  private var answered = false

  /** Whether the event has been built in this process. */
  val built: Boolean get() = body != null

  /** The event was built: [body] for the first send, [again] (the resent copy) for later ones. */
  fun built(body: String, again: String?) {
    if (this.body != null) return
    this.body = body
    this.again = again
  }

  /** The first send, while it has not been answered yet. */
  fun due(): String? = if (answered) null else body

  /** The engine answered [rc] to the first send: 0 recorded, 1 ignored (test mode off), -1 refused or not up. */
  fun answered(rc: Int) {
    if (rc >= 0) answered = true
  }

  /**
   * Test mode has just come on: the copy to send now. Null when there is
   * no event, or its first send is still due (that send covers it).
   */
  fun turnedOn(): String? = if (answered) again else null

  /** Not a field-test engine: nothing is sent again. */
  fun clear() {
    body = null
    again = null
  }
}
