package org.daal.desktop.vpn

import android.app.ActivityManager
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.daal.desktop.platform.DaalCoreBridge
import java.io.File

/**
 * A process whose page can no longer attach (wave 10, review repair-A1).
 *
 * Since wave 11 nothing marks a page broken: wry is patched so the old
 * activity's OnDestroy no longer ends the new page
 * (client-shell/tauri/vendor/wry-0.54.4/PATCHES.md), and MainActivity
 * (tools/patch-android-mainactivity.sh) no longer calls [markBroken].
 * Remove this, StayOn.brokenPage and the DaalVpnService hook once the phone
 * walk confirms a relaunch re-attaches its page. The text below describes
 * the wave 10 state.
 *
 * The process outlives its activity (the shell prevents the exit,
 * lib.rs), and a later activity re-attaches a page through wry's main
 * pipe. When Android relaunches the activity for a change the manifest
 * cannot declare (Android 12+: a resource overlay, such as a new
 * wallpaper with the colour palette on), the old onDestroy and the new
 * onCreate run in ONE main-thread message: the new pipe reads the old
 * activity's OnDestroy, unregisters itself, and from then on every page
 * of this process is one message out of step and stays blank. Nothing in
 * Kotlin can put that right (the message is wry's).
 *
 * So the process is marked [broken] (for good: only its end clears it)
 * and is ended as soon as that loses nothing ([StayOn.brokenPage]):
 *  - not while Daal's VPN service runs: that would drop the tunnel and
 *    let every app's traffic out directly;
 *  - not while a publisher operation runs (the shell's count,
 *    DaalCoreBridge.workInFlight, or a deploy helper process): ending a
 *    relay build mid-run can leave a paid server behind.
 * It is decided again at every chance: each open (MainActivity.onCreate),
 * the VPN service stopping after a Disconnect (DaalVpnService.onDestroy),
 * and, while only work holds it, every few seconds until the work ends
 * (the broken page cannot start new work). Ending it while the blank page
 * is on screen lets Android start the activity again in a fresh process.
 */
object PageGuard {
  private const val TAG = "DaalMain"

  /** How often a process kept only for work is looked at again. */
  private const val WORK_RECHECK_MS = 5_000L

  /** The page of this process can no longer attach. Never cleared. */
  @Volatile
  var broken: Boolean = false
    private set

  /** Main thread only: a re-check is already posted. */
  private var watching = false

  /** Main thread. */
  fun markBroken() {
    broken = true
  }

  /**
   * End the process if its page is broken and ending it loses nothing.
   * Main thread. Returns what was decided (null when the page is fine).
   */
  fun endIfSafe(ctx: Context, why: String): StayOn.PageAct? {
    if (!broken) return null
    val app = ctx.applicationContext
    val act = StayOn.brokenPage(vpnServiceRunning(app), workRunning())
    when (act) {
      StayOn.PageAct.END -> {
        Log.w(TAG, "page cannot attach ($why): ending the process (no VPN, no publisher work)")
        android.os.Process.killProcess(android.os.Process.myPid())
      }
      StayOn.PageAct.KEEP_FOR_VPN ->
        Log.e(TAG, "page cannot attach ($why): kept running for the VPN; ends after a Disconnect")
      StayOn.PageAct.KEEP_FOR_WORK -> {
        Log.w(TAG, "page cannot attach ($why): kept running until the publisher work ends")
        recheckLater(app)
      }
    }
    return act
  }

  /** While only work keeps the process, look again every few seconds. */
  private fun recheckLater(app: Context) {
    if (watching) return
    watching = true
    Handler(Looper.getMainLooper()).postDelayed({
      watching = false
      endIfSafe(app, "work check")
    }, WORK_RECHECK_MS)
  }

  /** Is Daal's VPN service running in this process? True when unsure. */
  fun vpnServiceRunning(ctx: Context): Boolean = try {
    val am = ctx.getSystemService(ActivityManager::class.java)
    @Suppress("DEPRECATION")
    am == null || am.getRunningServices(Int.MAX_VALUE).any {
      it.service.className == DaalVpnService::class.java.name
    }
  } catch (_: Throwable) {
    true
  }

  /** Does publisher work run? True when unsure. */
  fun workRunning(): Boolean {
    val counted = try {
      DaalCoreBridge.workInFlight()
    } catch (_: Throwable) {
      -1
    }
    return counted != 0 || childRunning()
  }

  /**
   * Has this process a child (the deploy helper, libdaal_deploy.so, runs
   * as one)? Read from /proc, where an app sees its own processes. A
   * sync wizard command and the moments between the helper's runs are
   * not counted by the shell; the helper itself is seen here.
   */
  private fun childRunning(): Boolean {
    val me = android.os.Process.myPid()
    val pids = File("/proc").list() ?: return false
    for (name in pids) {
      val pid = name.toIntOrNull() ?: continue
      if (pid == me) continue
      val stat = try {
        File("/proc/$pid/stat").readText()
      } catch (_: Throwable) {
        continue
      }
      // "pid (comm) state ppid ...": comm may hold spaces and parentheses.
      val rest = stat.substringAfterLast(')', "").trim().split(' ')
      if (rest.size > 1 && rest[1].toIntOrNull() == me) return true
    }
    return false
  }
}
