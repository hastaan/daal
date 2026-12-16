package org.daal.desktop.platform

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Process
import android.provider.Settings
import org.daal.desktop.vpn.ConsentVerdict
import org.daal.desktop.vpn.DaalVpnService

/**
 * Another app's VPN, as far as Daal can see without a permission
 * (field finding 2026-12-15: Psiphon as the Always-on VPN kept Daal's
 * VPN permission screen from showing). Both answers are yes / no /
 * unknown (null); no other app's name or address is ever kept, logged
 * or sent. Never throws.
 */
object OtherVpn {
  /** Android's secure setting holding the Always-on VPN app (hidden). */
  private const val ALWAYS_ON_VPN_APP = "always_on_vpn_app"

  /** Whether a VPN network that is not Daal's is up. */
  @Suppress("DEPRECATION")
  fun up(c: Context): Boolean? = try {
    val cm = c.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
    if (cm == null) {
      null
    } else {
      val me = Process.myUid()
      val sdk = Build.VERSION.SDK_INT
      val daal = DaalVpnService.isRunning()
      cm.allNetworks.any { n ->
        val caps = try { cm.getNetworkCapabilities(n) } catch (_: Throwable) { null }
        if (caps == null || !caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
          false
        } else {
          val owner = if (sdk >= Build.VERSION_CODES.Q) caps.ownerUid else -1
          ConsentVerdict.isOtherVpn(owner, me, sdk, daal)
        }
      }
    }
  } catch (_: Throwable) {
    null
  }

  /**
   * Whether the phone's Always-on VPN is another app. Best effort: the
   * setting is hidden, and Android 12 and later usually refuse an app
   * the read (SecurityException): then null.
   */
  fun alwaysOnOther(c: Context): Boolean? {
    var readOk = false
    val value = try {
      Settings.Secure.getString(c.contentResolver, ALWAYS_ON_VPN_APP).also { readOk = true }
    } catch (_: Throwable) {
      null
    }
    return ConsentVerdict.alwaysOnOther(value, readOk, c.packageName)
  }
}
