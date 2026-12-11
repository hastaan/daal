package org.daal.desktop.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.util.Log

/**
 * Boot and app update (F17 plan B). Both broadcasts are among the few
 * that may start a foreground service from the background, so when the
 * person wanted to be connected the tunnel comes back here at once;
 * the watchdog job is (re)scheduled for later kills.
 *
 * Not exported: the senders are the system.
 */
class StayOnReceiver : BroadcastReceiver() {

  override fun onReceive(context: Context, intent: Intent?) {
    val action = intent?.action ?: return
    if (action != Intent.ACTION_BOOT_COMPLETED && action != Intent.ACTION_MY_PACKAGE_REPLACED) return
    val what = if (action == Intent.ACTION_BOOT_COMPLETED) "boot" else "update"
    if (!StayOnStore.wanted(context)) {
      Log.i(TAG, "$what: not wanted; nothing to do")
      return
    }
    StayOnStore.scheduleWatchdog(context)
    val running = DaalVpnService.isRunning()
    val consent = try {
      VpnService.prepare(context) == null
    } catch (_: Throwable) {
      false
    }
    val noted = StayOnStore.noted(context)
    var act = StayOn.watchdog(true, running, consent, noted)
    when (act) {
      StayOn.Act.START -> if (!StayOnStore.startRestore(context)) {
        act = StayOn.afterStartRefused(noted)
        if (act == StayOn.Act.NOTIFY) StayOnStore.notifyOff(context, StayOn.offTap(consent, startRefused = true))
      }
      StayOn.Act.NOTIFY -> StayOnStore.notifyOff(context, StayOn.offTap(consent, startRefused = false))
      else -> {}
    }
    Log.i(TAG, "$what: running=$running consent=$consent act=$act")
  }

  private companion object {
    const val TAG = "StayOn"
  }
}
