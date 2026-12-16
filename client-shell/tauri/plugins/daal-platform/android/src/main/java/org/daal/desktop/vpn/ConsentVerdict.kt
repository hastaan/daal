package org.daal.desktop.vpn

/**
 * Why Android's VPN permission step did not give Daal the VPN. Pure
 * Kotlin: tested on a plain JVM (ConsentVerdictTest).
 *
 * Field finding 2026-12-15 (Iran): another app (Psiphon) was the phone's
 * "Always-on VPN". Android's consent screen then closes at once with
 * RESULT_CANCELED, before it shows anything, and the person saw only a
 * generic "something went wrong". Android does not tell an app which of
 * the two happened (the person said no, or another app holds the VPN),
 * and the always-on app's name is not readable without a system
 * permission. So the plugin judges from what it can see:
 *
 *  - [alwaysOnOther] true: the secure setting `always_on_vpn_app` was
 *    readable and names another app (best effort: Android 12+ usually
 *    refuses the read, which is then null);
 *  - the screen came back sooner than a person can read it and answer
 *    ([FAST_MS]);
 *  - another app's VPN is up ([otherVpnUp]) and the screen came back
 *    quickly ([QUICK_WITH_VPN_MS]).
 *
 * Anything else counts as the person's own "no". A readable setting
 * that names no other app does not override the timing (one setting
 * read on one phone is weaker evidence than the screen closing unseen).
 *
 * The codes are what the plugin rejects with; the page maps them to its
 * own sentence (client-ui/src/lib/vpnConsent.ts). The `why` words go
 * into the field-test `vpn` event (specs/field-test-v1.md §11.3).
 */
object ConsentVerdict {
  /** Another VPN app keeps Daal from getting the VPN. */
  const val CODE_BLOCKED = "consent_blocked_other_vpn"

  /** The person did not allow it (or Android did not say why). */
  const val CODE_DENIED = "consent_denied"

  /** Back sooner than this: nobody read the screen. */
  const val FAST_MS = 1_500L

  /**
   * With another app's VPN up, back sooner than this counts too. Kept
   * near [FAST_MS]: a person can answer Android's OK/Cancel screen in
   * 2–3 s, and a quick Cancel here would be reported as blocked.
   */
  const val QUICK_WITH_VPN_MS = 2_000L

  class Verdict(val blocked: Boolean, val why: String) {
    val code: String get() = if (blocked) CODE_BLOCKED else CODE_DENIED

    /** The field-test `vpn` event's `what`. */
    val what: String get() = if (blocked) "consent_blocked" else "consent_denied"
  }

  /**
   * [elapsedMs]: from asking to the answer, negative when not known.
   * [otherVpnUp], [alwaysOnOther]: null when not known.
   */
  fun judge(elapsedMs: Long, otherVpnUp: Boolean?, alwaysOnOther: Boolean?): Verdict = when {
    alwaysOnOther == true -> Verdict(true, "always_on_other")
    elapsedMs in 0 until FAST_MS -> Verdict(true, "fast_return")
    otherVpnUp == true && elapsedMs in 0 until QUICK_WITH_VPN_MS -> Verdict(true, "other_vpn_quick")
    else -> Verdict(false, "person")
  }

  /**
   * The `always_on_vpn_app` setting as read ([value], null when the read
   * failed): whether it names an app other than [ownPackage]. Null when
   * not known. The name itself is never kept.
   */
  fun alwaysOnOther(value: String?, readOk: Boolean, ownPackage: String): Boolean? = when {
    !readOk -> null
    value.isNullOrBlank() -> false
    else -> value.trim() != ownPackage
  }

  /**
   * Whether one VPN network is another app's. [ownerUid] is
   * NetworkCapabilities.getOwnerUid (Android 10+; -1 when not given,
   * and Android 12+ gives it only to the owner), [sdk] the phone's
   * version, [daalRunning] whether Daal's own VPN service is up.
   */
  fun isOtherVpn(ownerUid: Int, myUid: Int, sdk: Int, daalRunning: Boolean): Boolean = when {
    ownerUid == myUid -> false
    ownerUid >= 0 -> true
    // Android 12 and later name the owner to the owner itself: a VPN
    // network with no owner named is not Daal's.
    sdk >= 31 -> true
    else -> !daalRunning
  }
}
