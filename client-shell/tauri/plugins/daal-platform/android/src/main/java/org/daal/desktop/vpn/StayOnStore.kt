package org.daal.desktop.vpn

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobScheduler
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat
import org.daal.desktop.platform.R

/**
 * The Android half of [StayOn]: the saved "wanted" flag, the watchdog
 * job, and the one quiet "off" notification (F17 plan B).
 *
 * The flag lives in the app's private SharedPreferences ("daal_vpn"):
 * a boolean and nothing else, no route, no address. A panic wipe calls
 * [forget] itself (the shell's panic_wipe, through the plugin), whether
 * or not the page disconnected first: the flag can be set while the
 * service is not running (after a kill, before the watchdog restores it).
 */
object StayOnStore {
  private const val TAG = "StayOn"
  private const val PREFS = "daal_vpn"
  private const val KEY_WANTED = "wanted"
  private const val KEY_NOTED = "off_noted"

  /** The watchdog job's id (DaalVpnService's notification is 0xDAA1). */
  const val JOB_ID = 0xDAA2

  /** The "off" notification's id; not the foreground notification's. */
  private const val OFF_NOTE_ID = 0xDAA3

  /**
   * The one-off check after the screen or the task went away (wave 10,
   * StayOn.soonCheckAfterUiGone): StayOnJob, as the watchdog, once.
   */
  const val SOON_JOB_ID = 0xDAA4

  /** The soon check runs no earlier than this... */
  private const val SOON_MIN_MS = 5_000L

  /** ...and no later than this. */
  private const val SOON_MAX_MS = 60_000L

  /** How often the watchdog runs: Android's shortest period. */
  private const val PERIOD_MS = 15 * 60 * 1000L

  private fun prefs(ctx: Context) =
    ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

  fun wanted(ctx: Context): Boolean = try {
    prefs(ctx).getBoolean(KEY_WANTED, false)
  } catch (_: Throwable) {
    false
  }

  /**
   * Save the flag. When it goes false the watchdog is cancelled and the
   * "off" notification, if one shows, is taken away: nothing is left
   * that would connect again or show Daal's name.
   */
  fun setWanted(ctx: Context, v: Boolean) {
    try {
      val p = prefs(ctx)
      if (p.getBoolean(KEY_WANTED, false) == v && v) return
      val e = p.edit().putBoolean(KEY_WANTED, v)
      if (!v) e.putBoolean(KEY_NOTED, false)
      e.apply()
    } catch (t: Throwable) {
      Log.w(TAG, "could not save the flag: ${t.javaClass.simpleName}")
    }
    if (!v) {
      cancelWatchdog(ctx)
      cancelOffNote(ctx)
    }
    Log.i(TAG, "wanted=$v")
  }

  fun noted(ctx: Context): Boolean = try {
    prefs(ctx).getBoolean(KEY_NOTED, false)
  } catch (_: Throwable) {
    false
  }

  fun setNoted(ctx: Context, v: Boolean) {
    try {
      prefs(ctx).edit().putBoolean(KEY_NOTED, v).apply()
    } catch (_: Throwable) {}
  }

  /** The periodic, persisted watchdog; scheduled only if it is not already. */
  fun scheduleWatchdog(ctx: Context) {
    try {
      val js = ctx.getSystemService(Context.JOB_SCHEDULER_SERVICE) as? JobScheduler ?: return
      val pending = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
        js.getPendingJob(JOB_ID)
      } else {
        js.allPendingJobs.firstOrNull { it.id == JOB_ID }
      }
      if (pending != null) return
      val job = JobInfo.Builder(JOB_ID, ComponentName(ctx, StayOnJob::class.java))
        .setPeriodic(PERIOD_MS)
        // Kept across a reboot; needs RECEIVE_BOOT_COMPLETED.
        .setPersisted(true)
        .build()
      val rc = js.schedule(job)
      Log.i(TAG, "watchdog scheduled rc=$rc")
    } catch (t: Throwable) {
      Log.w(TAG, "watchdog could not be scheduled: ${t.javaClass.simpleName}")
    }
  }

  /**
   * One check 5 to 60 s from now (StayOnJob, id [SOON_JOB_ID]): if the
   * process died after its screen went away while the person wants to
   * be connected, it starts the service again in seconds, not after the
   * 15-minute watchdog. Not persisted (a reboot has its own start); a
   * second call replaces a pending one. A setWanted(false) or a [forget]
   * cancels it with the watchdog.
   */
  fun scheduleSoon(ctx: Context) {
    try {
      val js = ctx.getSystemService(Context.JOB_SCHEDULER_SERVICE) as? JobScheduler ?: return
      val job = JobInfo.Builder(SOON_JOB_ID, ComponentName(ctx, StayOnJob::class.java))
        .setMinimumLatency(SOON_MIN_MS)
        .setOverrideDeadline(SOON_MAX_MS)
        .build()
      val rc = js.schedule(job)
      Log.i(TAG, "soon check scheduled rc=$rc")
    } catch (t: Throwable) {
      Log.w(TAG, "soon check could not be scheduled: ${t.javaClass.simpleName}")
    }
  }

  /** Cancels the watchdog and the soon check: nothing is left that would connect again. */
  fun cancelWatchdog(ctx: Context) {
    try {
      val js = ctx.getSystemService(Context.JOB_SCHEDULER_SERVICE) as? JobScheduler
      js?.cancel(JOB_ID)
      js?.cancel(SOON_JOB_ID)
    } catch (_: Throwable) {}
  }

  /**
   * Ask for an unattended start (the job, the receiver). Android 12 and
   * later may refuse a foreground-service start from the background;
   * returns false then (and on any other failure).
   */
  fun startRestore(ctx: Context): Boolean = try {
    val i = Intent(ctx, DaalVpnService::class.java).setAction(DaalVpnService.ACTION_RESTORE)
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) ctx.startForegroundService(i) else ctx.startService(i)
    true
  } catch (t: Throwable) {
    // ForegroundServiceStartNotAllowedException (API 31+),
    // IllegalStateException (background start limits), SecurityException.
    Log.i(TAG, "start refused: ${t.javaClass.simpleName}")
    false
  }

  /**
   * One quiet notification, on the VPN notification's own low-importance
   * channel and with its title: Daal is off. [tap] says what a tap does
   * (StayOn.offTap): start the service ("Off. Tap to connect."; a tap on
   * a notification may start a foreground service, which the job may
   * not), or open Daal ("Off."), where the VPN permission can be asked
   * and the reason shows.
   */
  fun notifyOff(ctx: Context, tap: StayOn.Tap) {
    try {
      val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
        nm.getNotificationChannel(DaalVpnService.CHANNEL_ID) == null
      ) {
        val ch = NotificationChannel(
          DaalVpnService.CHANNEL_ID,
          ctx.getString(R.string.daal_vpn_channel_name),
          NotificationManager.IMPORTANCE_LOW,
        )
        ch.description = ctx.getString(R.string.daal_vpn_channel_description)
        nm.createNotificationChannel(ch)
      }
      val flags = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
      val connects = tap == StayOn.Tap.CONNECT
      val pi = if (connects) {
        val start = Intent(ctx, DaalVpnService::class.java).setAction(DaalVpnService.ACTION_START)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
          PendingIntent.getForegroundService(ctx, 1, start, flags)
        } else {
          PendingIntent.getService(ctx, 1, start, flags)
        }
      } else {
        ctx.packageManager.getLaunchIntentForPackage(ctx.packageName)
          ?.let { PendingIntent.getActivity(ctx, 2, it, flags) }
      }
      val text = ctx.getString(if (connects) R.string.daal_vpn_note_off else R.string.daal_vpn_note_off_open)
      val n = NotificationCompat.Builder(ctx, DaalVpnService.CHANNEL_ID)
        .setSmallIcon(android.R.drawable.ic_lock_lock)
        .setContentTitle(ctx.getString(R.string.daal_vpn_title))
        .setContentText(text)
        .setContentIntent(pi)
        .setAutoCancel(true)
        .setOnlyAlertOnce(true)
        .build()
      nm.notify(OFF_NOTE_ID, n)
      setNoted(ctx, true)
      Log.i(TAG, "off note shown tap=${if (connects) "connect" else "open"}")
    } catch (t: Throwable) {
      // POST_NOTIFICATIONS not granted (Android 13+), among others.
      Log.w(TAG, "off note not shown: ${t.javaClass.simpleName}")
    }
  }

  /**
   * Take the "off" notification away and allow the next one. Writes
   * only when one was noted, so a connect after [forget] does not bring
   * the prefs file back.
   */
  fun cancelOffNote(ctx: Context) {
    try {
      (ctx.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager)?.cancel(OFF_NOTE_ID)
    } catch (_: Throwable) {}
    if (noted(ctx)) setNoted(ctx, false)
  }

  /**
   * Panic wipe: nothing may be left that connects again or shows Daal's
   * name. The flag is cleared, the watchdog job cancelled, the "off"
   * notification taken away, and the prefs file deleted. Does not touch
   * the service or the engine (the wipe shuts the engine down itself).
   */
  fun forget(ctx: Context) {
    cancelWatchdog(ctx)
    try {
      (ctx.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager)?.cancel(OFF_NOTE_ID)
    } catch (_: Throwable) {}
    try {
      // commit, not apply: it waits for every earlier write, so none of
      // them can bring the file back after the delete below.
      prefs(ctx).edit().clear().commit()
    } catch (_: Throwable) {}
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
      try {
        ctx.applicationContext.deleteSharedPreferences(PREFS)
      } catch (_: Throwable) {}
    }
    Log.i(TAG, "forgotten (panic wipe)")
  }
}
