package org.daal.desktop.vpn

import org.daal.desktop.vpn.StartSequence.Origin

/**
 * Keeping the tunnel on after Android killed the app (F17 plan B).
 *
 * A WebView update force-stops every app that uses the WebView, Daal
 * and its tunnel included, and nothing started it again. Daal now saves
 * whether the person wants to be connected (the "wanted" flag,
 * [StayOnStore]) and three things act on it: a receiver for boot and
 * for an app update ([StayOnReceiver]), a job every 15 minutes
 * ([StayOnJob]), and Android's own Always-on VPN (a start by the
 * system). Each of them starts DaalVpnService, which loads the engine
 * itself (DaalCoreBridge.ensureEngine) and connects automatically.
 *
 * Every decision is here, with no Android in it, so it is tested on a
 * plain JVM (StayOnTest). The rules:
 *
 *  - Connect (a person) and a start by the system set the flag. A
 *    restore by the job or the receiver leaves it as it is.
 *  - Disconnect (a person) and another VPN taking over (onRevoke) clear
 *    it. The service being destroyed by Android leaves it: that is the
 *    kill this exists for.
 *  - A start that ends with nothing connected clears it when a person
 *    asked (they saw it fail, and nothing should take the phone over
 *    later without them) and when a first start by the system or a
 *    restore gets a verdict that says trying again cannot help. Any
 *    other start by the system or a restore keeps the phone closed and
 *    keeps trying, as an in-session reconnect does whatever the verdict
 *    (owner decision, 2026-12-11).
 *  - When Android refuses to let the job start the service in the
 *    background (Android 12 and later), one quiet notification says
 *    Daal is off; its tap starts the service. When a tap could not
 *    connect (no VPN permission, or a verdict that cannot pass) the
 *    notification only says Daal is off, and its tap opens Daal.
 */
object StayOn {

  /** What the saved flag becomes after a start of this [origin]. */
  fun afterStart(origin: Origin, wanted: Boolean): Boolean =
    if (origin == Origin.RESTORE) wanted else true

  /** Why the service is stopping. */
  enum class Stop {
    /** Disconnect. (A panic wipe also forgets the flag itself: StayOnStore.forget.) */
    PERSON,

    /** Another VPN took over, or the person turned Daal off in the system's VPN settings. */
    REVOKE,

    /** The service was destroyed: by Android, or after one of the two above. */
    DESTROY,
  }

  /** What the saved flag becomes when the service stops. */
  fun afterStop(why: Stop, wanted: Boolean): Boolean = when (why) {
    Stop.PERSON, Stop.REVOKE -> false
    Stop.DESTROY -> wanted
  }

  /**
   * The automatic connect's verdicts (core/abi/connect_auto_verdict.go)
   * after which searching again cannot help: nothing is imported, every
   * file needs replacing, the build cannot tunnel. Anything else (a
   * network that is down, a relay that does not answer, everything
   * cooling down) can pass. "store_unreadable" is not here: a store that
   * is locked or busy for a moment says nothing about what the person
   * holds, so the start holds and tries again.
   *
   * Only a first start by the system or a restore acts on this list; a
   * reconnect during a session holds whatever the verdict.
   */
  val GIVE_UP_VERDICTS: Set<String> = setOf(
    "no_routes",
    "all_need_new_file",
    "all_expired_or_revoked",
    "none_usable",
    "no_data_plane",
  )

  fun givesUp(verdict: String): Boolean = verdict in GIVE_UP_VERDICTS

  /**
   * What the saved flag becomes after a start of [origin] ended with
   * nothing connected. [verdict] is the engine's, or null when the
   * engine could not be asked (not loadable, not started): then a
   * restore keeps the flag, so the next job tries again.
   */
  fun afterDown(origin: Origin, verdict: String?, wanted: Boolean): Boolean = when {
    origin == Origin.PERSON -> false
    verdict != null && givesUp(verdict) -> false
    else -> wanted
  }

  /**
   * Whether the quiet "off" notification is due after a start that ended
   * with nothing connected: only for a start nobody watched, when it is
   * the end of the wish to be connected, and once.
   */
  fun noteAfterDown(origin: Origin, wantedBefore: Boolean, wantedAfter: Boolean, noted: Boolean): Boolean =
    origin != Origin.PERSON && wantedBefore && !wantedAfter && !noted

  /** What the watchdog job does. */
  enum class Act { NOTHING, START, NOTIFY, CANCEL }

  /**
   * The watchdog's decision.
   *
   * @param wanted the saved flag
   * @param running DaalVpnService exists in this process
   * @param consent the VPN permission is still granted (VpnService.prepare is null)
   * @param noted the "off" notification was already shown since the last connect
   */
  fun watchdog(wanted: Boolean, running: Boolean, consent: Boolean, noted: Boolean): Act = when {
    !wanted -> Act.CANCEL
    running -> Act.NOTHING
    !consent -> if (noted) Act.NOTHING else Act.NOTIFY
    else -> Act.START
  }

  /** Android refused the start (background limits): tell once. */
  fun afterStartRefused(noted: Boolean): Act = if (noted) Act.NOTHING else Act.NOTIFY

  /** What a tap on the "off" notification does. */
  enum class Tap {
    /** Start the service straight away ("Off. Tap to connect."). */
    CONNECT,

    /** Open Daal ("Off."): consent can be asked there, and the reason shows. */
    OPEN_APP,
  }

  /**
   * A tap may connect at once only when that can work: Android refused a
   * background start while the VPN permission is still granted. With no
   * consent the start would fail without asking for it, and after a
   * verdict that cannot pass ([startRefused] false) it would fail the
   * same way; both open Daal instead.
   */
  fun offTap(consent: Boolean, startRefused: Boolean): Tap =
    if (consent && startRefused) Tap.CONNECT else Tap.OPEN_APP

  /** DaalCoreBridge.ensureEngine's answer. */
  enum class Boot { READY, NOT_STARTED, UNAVAILABLE }

  /** 0 = ready, 1 = loaded but not started, anything else = cannot load. */
  fun bootFromCode(rc: Int): Boot = when (rc) {
    0 -> Boot.READY
    1 -> Boot.NOT_STARTED
    else -> Boot.UNAVAILABLE
  }
}

/**
 * PH-24d: is the TUN this service built still the one the engine holds?
 *
 * The service hands the TUN's descriptor to the engine and keeps only
 * its number and what `fstat` said about it then. A start that finds a
 * TUN "held" reuses it (a switch builds no new interface), so a
 * descriptor that has since been closed, or whose number now names
 * another file, must not count as held: the start would hand the engine
 * a route with nothing behind it.
 *
 * What it can see is limited: every TUN descriptor is an open of
 * /dev/tun, so all of them have the same stamp, and an interface the
 * system tears down leaves Daal's descriptor open with that same stamp.
 * It catches a descriptor Daal's own process closed (an engine shutdown,
 * a panic wipe) whose number is now free or names another kind of file;
 * not a TUN the system killed (PH-24d-sys, still open).
 */
object TunCheck {

  /** What `fstat` says about a descriptor. */
  data class Stamp(val dev: Long, val ino: Long, val rdev: Long)

  /**
   * [held] is the service's own flag; [built] the stamp taken when the
   * TUN was handed over (null when it could not be taken: then the flag
   * alone decides, as before); [now] the stamp taken now (null when the
   * descriptor is closed).
   */
  fun stillHeld(held: Boolean, built: Stamp?, now: Stamp?): Boolean = when {
    !held -> false
    built == null -> true
    else -> now == built
  }
}
