package org.daal.desktop.vpn

import android.app.job.JobParameters
import android.app.job.JobService
import android.net.VpnService
import android.util.Log
import org.daal.desktop.platform.FieldTestFacts

/**
 * The watchdog (F17 plan B): every 15 minutes, persisted across a
 * reboot. A WebView update force-stops Daal with its tunnel; the job
 * survives that (it is dropped only by a force-stop from Settings), and
 * this is what brings the tunnel back on phones where nothing else
 * does (Android 11 to 13 on the family's Samsung A-series).
 *
 * What it does is [StayOn.watchdog]. A start goes through
 * [StayOnStore.startRestore]; on Android 12 and later a job may be
 * refused a foreground-service start unless Daal is left out of battery
 * optimisation, and then one quiet notification says Daal is off.
 *
 * The same job also runs once, 5 to 60 s after the screen or the task
 * went away while the person wants to be connected (id
 * StayOnStore.SOON_JOB_ID, wave 10): the process normally outlives its
 * activity, so it finds the service running and does nothing; if the
 * process died anyway it starts it again in seconds.
 *
 * Runs on the main thread and returns at once: the service does the
 * work.
 */
class StayOnJob : JobService() {

  override fun onStartJob(params: JobParameters?): Boolean {
    val wanted = StayOnStore.wanted(this)
    val running = DaalVpnService.isRunning()
    val consent = try {
      VpnService.prepare(this) == null
    } catch (_: Throwable) {
      false
    }
    val noted = StayOnStore.noted(this)
    val act = StayOn.watchdog(wanted, running, consent, noted)
    var outcome = act
    when (act) {
      StayOn.Act.CANCEL -> StayOnStore.cancelWatchdog(this)
      // No VPN permission: a tap must open Daal, where it can be asked.
      StayOn.Act.NOTIFY -> StayOnStore.notifyOff(this, StayOn.offTap(consent, startRefused = false))
      StayOn.Act.START -> if (!StayOnStore.startRestore(this)) {
        outcome = StayOn.afterStartRefused(noted)
        if (outcome == StayOn.Act.NOTIFY) StayOnStore.notifyOff(this, StayOn.offTap(consent, startRefused = true))
      }
      StayOn.Act.NOTHING -> {}
    }
    Log.i(TAG, "watchdog: wanted=$wanted running=$running consent=$consent noted=$noted act=$act outcome=$outcome job=${params?.jobId}")
    // Field test (§11.3): the decision, for a test phone's record. Returns
    // at once; held until the engine is up (the restore starts it).
    FieldTestFacts.watchdog(this, watchdogDecision(act, outcome, running), watchdogWhy(act, outcome))
    return false
  }

  override fun onStopJob(params: JobParameters?): Boolean = false

  /** §11.3 `decision`: restart | skip | ok. */
  private fun watchdogDecision(act: StayOn.Act, outcome: StayOn.Act, running: Boolean): String = when {
    act == StayOn.Act.START && outcome == StayOn.Act.START -> "restart"
    act == StayOn.Act.NOTHING && running -> "ok"
    else -> "skip"
  }

  /** §11.3 `why`: the decision's own word, and what a refused start became. */
  private fun watchdogWhy(act: StayOn.Act, outcome: StayOn.Act): String =
    if (act == outcome) act.name.lowercase() else "start_refused_" + outcome.name.lowercase()

  private companion object {
    const val TAG = "StayOn"
  }
}
