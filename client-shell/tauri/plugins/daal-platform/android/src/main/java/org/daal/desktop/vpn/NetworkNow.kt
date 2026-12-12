package org.daal.desktop.vpn

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.NetworkCapabilities
import android.os.Build
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import java.net.Inet4Address
import java.net.Inet6Address

/**
 * The phone's default network RIGHT NOW, read once, described the way
 * the service's network watch describes it (NetworkWatch.describe).
 *
 * WHY. After a Disconnect the service stops watching the network, yet
 * the engine still files what it remembers under the network it was
 * last told about. vpn_status compares the two (`network_same`), so the
 * Files and Home pages can keep saying "Works here" of a route that
 * carried here a moment ago — and stop the moment the phone is on
 * another network.
 *
 * It registers nothing, keeps nothing and logs nothing (least of all the
 * id). [capsOf] / [linkOf] / [simOperator] are the same readings
 * DaalVpnService and FieldProbeWatch make: if they ever drift apart the
 * ids differ and the answer is "not the same network" — safe, the
 * grades are only hidden again.
 */
object NetworkNow {

  /** Null when there is no default network, it is a VPN, or anything throws. */
  fun facts(context: Context): NetworkWatch.Facts? = try {
    val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
    val active = cm?.activeNetwork
    if (cm == null || active == null) {
      null
    } else {
      val caps = cm.getNetworkCapabilities(active)?.let { capsOf(context, it) }
      val link = cm.getLinkProperties(active)?.let { linkOf(it) }
      NetworkWatch.describe(caps, link)
    }
  } catch (_: Throwable) {
    null
  }

  private fun capsOf(context: Context, caps: NetworkCapabilities): NetworkWatch.Caps {
    val cellular = caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)
    return NetworkWatch.Caps(
      wifi = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),
      cellular = cellular,
      ethernet = caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET),
      vpn = caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) ||
        !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN),
      validated = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED),
      notMetered = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) ||
        (
          Build.VERSION.SDK_INT >= Build.VERSION_CODES.R &&
            caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_TEMPORARILY_NOT_METERED)
          ),
      operator = if (cellular) simOperator(context) else "",
    )
  }

  private fun simOperator(context: Context): String = try {
    var tm = context.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
    val sub = SubscriptionManager.getDefaultDataSubscriptionId()
    if (tm != null && sub != SubscriptionManager.INVALID_SUBSCRIPTION_ID) tm = tm.createForSubscriptionId(sub)
    tm?.simOperator.orEmpty()
  } catch (_: Throwable) {
    ""
  }

  private fun linkOf(link: LinkProperties): NetworkWatch.Link {
    val subnets = ArrayList<String>()
    var gw4 = ""
    var gw6 = ""
    try {
      for (la in link.linkAddresses) {
        val a = la.address
        if (a is Inet4Address) subnets.add(NetworkWatch.subnet(a.address, la.prefixLength))
      }
      for (r in link.routes) {
        if (!r.isDefaultRoute) continue
        val g = r.gateway ?: continue
        if (g.isAnyLocalAddress) continue
        if (g is Inet4Address && gw4.isEmpty()) gw4 = g.hostAddress.orEmpty()
        if (g is Inet6Address && gw6.isEmpty()) gw6 = g.hostAddress.orEmpty()
      }
    } catch (_: Throwable) {}
    return NetworkWatch.Link(subnets, gw4, gw6)
  }
}
