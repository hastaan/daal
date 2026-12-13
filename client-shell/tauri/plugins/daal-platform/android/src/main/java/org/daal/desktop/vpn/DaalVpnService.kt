package org.daal.desktop.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.system.Os
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import android.util.Log
import androidx.core.app.NotificationCompat
import org.json.JSONObject
import java.net.Inet4Address
import java.net.Inet6Address
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.daal.desktop.platform.DaalCoreBridge
import org.daal.desktop.platform.FieldTestFacts
import org.daal.desktop.platform.R
import org.daal.desktop.vpn.StartSequence.Origin
import org.daal.desktop.vpn.StartSequence.Outcome

/**
 * Phase 45 — Real `VpnService` lifecycle. Replaces the legacy stub
 * (which lived under `ai.daal.app.vpn`, leaked the fd by closing the
 * ParcelFileDescriptor after Builder.establish(), and used the wrong
 * DaalCoreBridge entry point).
 *
 * Lifecycle on `ACTION_START`:
 *   1. Promote to foreground with a low-importance "tunnel active"
 *      notification.
 *   2. Wire the protect callback into DaalCoreBridge BEFORE the
 *      engine has any chance to open an upstream socket.
 *   3. DaalCoreBridge.routePrecheck(routeId) — would the engine refuse
 *      this route? If so nothing below happens (see SWITCHING).
 *   4. ONLY IF NO TUN IS HELD: `Builder.establish()` the TUN inbound,
 *      hand the fd to the engine via DaalCoreBridge.setTunFd and detach
 *      it (the engine takes ownership; we must not close the
 *      ParcelFileDescriptor). A start that finds a TUN held is a switch
 *      and reuses it.
 *   5. Call DaalCoreBridge.setRoute(routeId) — this is what triggers
 *      Start() on the in-process driver.
 *   6. DaalCoreBridge.setTunnelRefresh(true) — put the engine's own
 *      scheduled fetches on the tunnel via its loopback SOCKS inlet.
 *   7. Start the scheduler pump (see startSchedulerPump).
 *
 * SWITCHING — a route is connected and Connect is tapped on another.
 * The old route must keep carrying traffic until the engine has
 * accepted the new one, and a new route that is refused or does not
 * carry must not leave the person disconnected. `Builder.establish()`
 * tears down the interface the old route is using, so a switch never
 * calls it: the TUN is built once per connection and the engine gives
 * each route's instance its own duplicate of it. What happens when the
 * new route does not come up is decided in StartSequence and
 * SwitchPolicy (pure, unit tested): the old route is kept if the engine
 * still carries it, reconnected if it does not, and only with nothing
 * to go back to does the service stop.
 *
 * AUTOMATIC CONNECT — `ACTION_START` with no route id (and a start by
 * the system: always-on VPN, a restart after the process was killed).
 * The service does not choose a route. Steps 1–2, then step 4 (a TUN
 * only if none is held), then DaalCoreBridge.connectAuto(): the engine
 * picks among every usable route, tries them in order and keeps the
 * first that carries (StartSequence.runAuto). The route it ended on is
 * what the service reports; when it found none, the engine's verdict
 * code is left in the note vpnStatus carries and everything is
 * released.
 *
 * While connected this way THE ENGINE MAY MOVE TO ANOTHER ROUTE BY
 * ITSELF when the one in use stops carrying. That is not an error and
 * needs nothing rebuilt (the TUN is the service's and stays). The
 * service only follows: `followOnce` reads the engine's state every
 * FOLLOW_SECONDS, and whenever the page asks for vpnStatus, and
 * publishes the route that is actually running (SwitchPolicy.follow).
 * If the engine runs out of routes, the TUN is KEPT — the person did
 * not ask to be disconnected, and releasing it would put their traffic
 * back on the open network without a word — and the service asks the
 * engine to search again, backing off (SwitchPolicy.retryDelayMs),
 * until a route carries or the person disconnects. The notification
 * names no route in this mode.
 *
 * THE NETWORK UNDER THE TUNNEL. The engine cannot see the phone's
 * network; this service can, and tells it (DaalCoreBridge.networkFacts:
 * kind, an opaque id, validated, metered). A
 * ConnectivityManager.NetworkCallback is registered from the first
 * start until the stop — also while holding, which is when "the
 * network is back" matters most — for the best network that has
 * internet and is NOT a VPN (see startNetworkWatch for why it is not
 * the default-network callback: with the tunnel up Android answers
 * that one with this app's own VPN). An event that is about a VPN network
 * all the same is dropped. What is sent and when — the first facts at
 * once, later changes after they settle, identical facts once, a lost
 * network as kind "none" — is NetworkWatch (pure, unit tested). The
 * engine calls are made on a thread of their own (`network`), never
 * the control thread: a connect in flight there can block for the
 * whole search, and that is exactly when the engine should learn that
 * the phone has no network. While holding, a network that has just
 * appeared (or just been validated) starts a search at once instead of
 * waiting out the retry backoff (NetworkWatch.retryNow). Needs ACCESS_NETWORK_STATE
 * (a normal permission: no dialog), declared in this module's
 * manifest. No location permission: no SSID is read.
 *
 * On `ACTION_STOP` / `onRevoke` / `onDestroy`:
 *   1. stop the scheduler pump
 *   2. DaalCoreBridge.setTunnelRefresh(false)
 *   3. DaalCoreBridge.clearRoute()
 *   4. DaalCoreBridge.clearTunFd()  (engine closes the fd)
 *   5. stopForeground + stopSelf (at once, on the main thread; 1–4
 *      follow on the control thread — see THREADING).
 *
 * Ordering matters, and every pair below has a failure behind it:
 * registerProtectCallback before setTunFd, setTunFd before setRoute,
 * setRoute before setTunnelRefresh(true) (the inlet is not bound until
 * the instance starts), setTunnelRefresh(false) before clearRoute (never
 * advertise a dialer for a listener that is going away), clearRoute
 * before clearTunFd.
 *
 * THREADING — nothing that touches the engine runs on the main thread.
 *
 * `engine_set_route` does not return when the engine has started: it
 * returns when the engine has PROVED the route, by one real round trip
 * through it (core/engine/proof.go). That is a few milliseconds on a
 * good route, about 8 s on a dead one, up to ~30 s on a link that is
 * crawling, and minutes on a cold tor route. Service callbacks
 * (onStartCommand, onRevoke, onDestroy) run on the application's main
 * thread — the same thread that draws the WebView — so calling it there
 * froze the whole app for the length of the check and, past 5 s, earned
 * an "isn't responding" dialog on exactly the routes that do not work.
 *
 * So every engine call goes through ONE single-thread executor
 * (`control`), which is what keeps the ordering above: a start and the
 * teardown that follows it cannot interleave, they queue. The main
 * thread only does what must happen there promptly — startForeground
 * (Android kills a foreground service that has not called it within
 * 5 s), stopForeground, stopSelf — and returns.
 *
 * CANCELLING A CHECK. A Disconnect while the route is still being
 * checked must not wait behind the check it is trying to stop: the
 * teardown is queued BEHIND the blocked start. `engine_clear_route` is
 * the engine's cancel — it is safe from any thread, abandons a check in
 * flight at once (the blocked setRoute returns an error), and is
 * harmless when nothing is running — so a stop request calls it from a
 * short-lived thread of its own until the start has let go, and only
 * then does the queued teardown run. `generation` is how a start learns
 * it has been superseded: every start and every stop takes a new number,
 * and a start that is no longer the newest leaves at once, undoing
 * nothing — a stop's teardown is queued right behind it, and a newer
 * start carries on from the TUN and the route it leaves.
 *
 * A NEWER START cancels the same way, for the same reason (it is queued
 * behind the check of the start it replaces), with one difference:
 * clearRoute also disconnects a route that is CONNECTED, so it is
 * called only while the older start is actually inside its connection
 * check (SwitchPolicy.cancelStep).
 *
 * STAYING ON (F17). A WebView update force-stops the app with its
 * tunnel. The person's wish to be connected is saved (StayOnStore) and
 * acted on by Always-on VPN (a start by the system), the boot / app
 * update receiver and a 15-minute watchdog job (ACTION_RESTORE). In
 * such a process no activity has loaded the engine: every start first
 * asks DaalCoreBridge.ensureEngine, which loads and starts it once per
 * process. The decisions are StayOn (pure, unit tested).
 *
 * The process OUTLIVES THE ACTIVITY (wave 10): a Recents swipe, "Don't
 * keep activities" or a reclaim destroys the activity, and the shell
 * prevents the exit Tauri would make then (lib.rs, `.run(...)`), so this
 * service and its tunnel stay; a new activity re-attaches a page. The
 * one-off soon check (onTaskRemoved, the plugin's onDestroy) is only a
 * safety net for a process that dies anyway.
 *
 * LOGGING. Every start, stop, supersede and teardown writes Log.i lines
 * with the generation, the route id and the return code of each engine
 * call (tag DaalVpnService). Route ids and closed codes only: nothing
 * read from a file, no address, no credential.
 *
 * The page shows "Checking the connection…" for as long as the check
 * runs: it reads `route_check: "verifying"` from the engine's
 * diagnostics, which it polls — vpnStart resolved long before.
 */
class DaalVpnService : VpnService() {

  /** Non-null exactly while the tunnel is up; see startSchedulerPump. */
  @Volatile private var schedulerPump: ScheduledExecutorService? = null

  private val mainHandler = Handler(Looper.getMainLooper())

  /** MAIN THREAD ONLY. Non-null exactly while the callback is registered. */
  private var netCallback: ConnectivityManager.NetworkCallback? = null

  /** Decides what the engine is told about the network, and when. */
  private val netWatch = NetworkWatch()

  /**
   * Open once facts have reached the engine since the watch started
   * (sendNetwork, engine_rc >= 0); null while the watch is not running.
   * See factsBeforeSearch.
   */
  @Volatile private var factsIn: CountDownLatch? = null

  /** Main thread. Asks [netWatch] what is due and sends it. */
  private val netFlush = Runnable { flushNetwork() }

  override fun onCreate() {
    super.onCreate()
    live = this
  }

  override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
    when (intent?.action) {
      ACTION_START -> {
        // No route id = connect automatically: the engine picks.
        val routeId = intent.getStringExtra(EXTRA_ROUTE_ID)?.trim().orEmpty()
        // While the service holds an unattended reconnect, a person's
        // Connect / "Try again" joins it (StayOn.personJoinsHold): it
        // searches at once and, when nothing carries, the hold goes on —
        // the TUN stays closed and the wish stays. As a first connect it
        // tore the hold down and turned stay-on off (wave 9).
        val joins = StayOn.personJoinsHold(routeId.isEmpty(), inHold, isHolding())
        stayOnAfterStart(Origin.PERSON)
        beginStart(
          routeId.ifEmpty { null },
          reconnect = joins,
          attempt = 0,
          why = if (joins) "ACTION_START while holding" else "ACTION_START",
          // The hold keeps its own origin: it is the hold's search.
          origin = if (joins) startOrigin else Origin.PERSON,
        )
        return START_STICKY
      }
      ACTION_STOP -> {
        requestStop("ACTION_STOP", StayOn.Stop.PERSON)
        stopSelf()
        return START_NOT_STICKY
      }
      ACTION_RESTORE -> {
        // The watchdog job or the boot / update receiver, after a kill.
        // The person may have disconnected since it decided: then go
        // foreground (Android requires it after startForegroundService)
        // and stop at once.
        if (!StayOn.afterStart(Origin.RESTORE, StayOnStore.wanted(this))) {
          // Nothing in flight and no TUN: this start is the only reason
          // the service exists. Otherwise leave what runs alone.
          val idle = !tunUp && finishedStartGen == lastStartGen
          Log.i(TAG, "restore: no longer wanted; ${if (idle) "stopping" else "leaving what runs"}")
          try {
            promoteToForeground(
              when {
                idle -> getString(R.string.daal_vpn_note_connecting)
                connected -> noteActive(if (autoMode) null else activeRouteId)
                else -> noteHolding()
              },
            )
          } catch (_: Throwable) {}
          if (!idle) return START_STICKY
          stopForeground(STOP_FOREGROUND_REMOVE)
          stopSelf()
          return START_NOT_STICKY
        }
        beginStart(null, reconnect = false, attempt = 0, why = "restore", origin = Origin.RESTORE)
        return START_STICKY
      }
      else -> {
        // Started by the system, with no route: always-on VPN (and the
        // start at boot that comes with it), or a restart after the
        // process was killed. There is no route id to go back to and
        // none is needed — the engine picks. The engine is loaded and
        // started here if no activity did (ensureEngine, first step of
        // runAuto); one that cannot be is found out before anything is
        // built, and the service stops.
        Log.i(TAG, "onStartCommand by the system (action=${if (intent == null) "none" else "other"}); connecting automatically")
        stayOnAfterStart(Origin.SYSTEM)
        beginStart(null, reconnect = false, attempt = 0, why = "system start", origin = Origin.SYSTEM)
        return START_STICKY
      }
    }
  }

  /** Main thread. Save the wish to be connected and keep the watchdog. */
  private fun stayOnAfterStart(origin: Origin) {
    val now = StayOn.afterStart(origin, StayOnStore.wanted(this))
    StayOnStore.setWanted(this, now)
    if (now) StayOnStore.scheduleWatchdog(this)
  }

  /**
   * Main thread. Queues a start on the control thread: of [routeId], or
   * — when it is null — an automatic connect. [reconnect] marks the
   * service's own retry after the engine ran out of routes ([attempt]
   * counts them); it is never set for a request by a person.
   */
  private fun beginStart(routeId: String?, reconnect: Boolean, attempt: Int, why: String, origin: Origin = startOrigin) {
    val auto = routeId == null
    // Main thread: only what Android requires here, promptly. A start
    // by the system may not be allowed to go foreground (Android 12+,
    // from the background); the connect is still attempted.
    try {
      promoteToForeground(
        when {
          reconnect -> noteHolding()
          auto -> getString(R.string.daal_vpn_note_connecting)
          else -> noteActive(routeId)
        },
      )
    } catch (t: Throwable) {
      Log.w(TAG, "could not go foreground ($why): ${t.javaClass.simpleName}")
    }
    // Before the connect is queued: the engine should know what
    // network it is on (or that there is none) while it searches.
    // [firstFacts] is released once the first report has reached the
    // engine (null: the watch was already running, or Android has not
    // described the network yet); the connect below waits for it.
    val firstFacts = startNetworkWatch()
    // Everything else — including the seconds-long connection
    // check inside setRoute / connectAuto — on the control thread.
    val gen: Int
    val previousStart: Int
    synchronized(lifecycleLock) {
      previousStart = lastStartGen
      gen = generation.incrementAndGet()
      lastStartGen = gen
      // A route picked by hand takes the connection back from the
      // engine's automatic connect; an automatic start hands it over.
      autoMode = auto
      // Retries (and the network-is-back search) carry the origin of
      // the start they continue.
      startOrigin = origin
    }
    val what = if (auto) "auto" else "route=$routeId"
    Log.i(TAG, "start requested gen=$gen $what origin=$origin ($why)" + if (reconnect) " retry=$attempt" else "")
    // Field test (§11.3): returns at once; nothing without test mode.
    FieldTestFacts.vpn(this, "start", gen, ftWhy(why), attempt) { FieldTestFacts.originOf(origin, reconnect) }
    if (finishedStartGen < previousStart) {
      // An older start is queued or running. This one is queued
      // BEHIND it on the control thread, and the older one may be
      // inside a connection check that lasts seconds (minutes, on a
      // cold tor route): it is cancelled, not waited for.
      Log.i(TAG, "supersede: start gen=$gen replaces start gen=$previousStart still in flight")
      cancelInFlight(previousStart, stopping = false)
    }
    control.execute {
      // The engine's order of routes, and whether it tries one alone or
      // two together, depend on which network it believes it is on.
      // Bounded: a connect is never held up for long by a report.
      try {
        if (firstFacts != null && !firstFacts.await(NetworkWatch.FIRST_FACTS_WAIT_MS, TimeUnit.MILLISECONDS)) {
          Log.w(TAG, "network: the first report had not reached the engine when start gen=$gen began")
        }
      } catch (_: InterruptedException) {
        Thread.currentThread().interrupt()
      }
      var downVerdict: String? = null
      val outcome = try {
        start(routeId, gen, reconnect, origin) { downVerdict = it }
      } catch (t: Throwable) {
        Log.e(TAG, "start gen=$gen $what threw: ${t.javaClass.simpleName}: ${t.message}")
        // Where it stopped is unknown, so nothing is assumed to be
        // up: release everything.
        teardownEngine("start gen=$gen threw")
        Outcome.DOWN
      } finally {
        // Under cancelLock: a cancel thread checks this and calls
        // clearRoute under the same lock, so once this start is
        // marked finished no late cancel can land on the start
        // queued behind it.
        synchronized(cancelLock) { finishedStartGen = gen }
      }
      Log.i(TAG, "start end gen=$gen $what outcome=$outcome connected=$connected on=${activeRouteId ?: "-"}")
      // A hold is entered in hold(); a route up or everything released ends it.
      if (outcome == Outcome.UP || outcome == Outcome.DOWN) inHold = false
      if (generation.get() == gen) stayOnAfterOutcome(outcome, origin, downVerdict)
      if (outcome == Outcome.DOWN && generation.get() == gen) {
        // Nothing is connected and nothing replaced this request:
        // there is no tunnel to keep a foreground service for. (If
        // a stop or a newer start superseded this one, the service's
        // fate is theirs to decide.)
        mainHandler.post {
          if (generation.get() == gen) {
            stopNetworkWatch()
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
          }
        }
      }
      if (outcome == Outcome.HOLDING) scheduleRetry(gen, attempt + 1)
    }
  }

  /**
   * Any thread. The engine ran out of routes while the person was
   * connected automatically; ask it to search again after a pause.
   * Dropped if anything else is asked for in the meantime (a stop, a
   * route picked by hand, another Connect): [gen] is then no longer the
   * newest request.
   */
  /**
   * Control thread. What the end of a start means for the wish to be
   * connected (StayOn.afterDown): a person's start that failed, or a
   * verdict after which searching cannot help, ends it; a start nobody
   * watched says so once ("off" notification). A route that is up
   * takes an "off" notification away.
   */
  private fun stayOnAfterOutcome(outcome: Outcome, origin: Origin, verdict: String?) {
    when (outcome) {
      Outcome.UP -> StayOnStore.cancelOffNote(this)
      Outcome.DOWN -> {
        val before = StayOnStore.wanted(this)
        val after = StayOn.afterDown(origin, verdict, before)
        val noted = StayOnStore.noted(this)
        if (after != before) StayOnStore.setWanted(this, after)
        // The wish ended on a verdict that cannot pass: a tap that
        // connects would fail the same way, so it opens Daal.
        if (StayOn.noteAfterDown(origin, before, after, noted)) {
          StayOnStore.notifyOff(this, StayOn.offTap(consent = true, startRefused = false))
        }
        Log.i(TAG, "stay on: origin=$origin verdict=${verdict ?: "-"} wanted=$before->$after")
      }
      else -> {}
    }
  }

  private fun scheduleRetry(gen: Int, attempt: Int) {
    val delay = SwitchPolicy.retryDelayMs(attempt)
    Log.i(TAG, "auto: retry=$attempt in ${delay / 1000}s (after gen=$gen)")
    mainHandler.postDelayed({
      if (generation.get() == gen && autoMode && !connected) {
        beginStart(null, reconnect = true, attempt = attempt, why = "retry")
      }
    }, delay)
  }

  override fun onRevoke() {
    requestStop("onRevoke", StayOn.Stop.REVOKE)
    super.onRevoke()
  }

  /**
   * The person swiped Daal away in Recents. The process stays (the shell
   * prevents its exit, wave 10) and so does the tunnel; the soon check
   * is only a safety net in case the process dies anyway.
   */
  override fun onTaskRemoved(rootIntent: Intent?) {
    val soon = StayOn.soonCheckAfterUiGone(StayOnStore.wanted(this))
    if (soon) StayOnStore.scheduleSoon(this)
    Log.i(TAG, "task removed; soon check=$soon")
    super.onTaskRemoved(rootIntent)
  }

  override fun onDestroy() {
    requestStop("onDestroy", StayOn.Stop.DESTROY)
    if (live === this) live = null
    super.onDestroy()
    // A process whose page can no longer attach was kept only for the
    // tunnel (PageGuard): once the person no longer wants it, end the
    // process a moment later (the service gone from the list, its
    // teardown done), so the next open starts clean. Not while the wish
    // stays: a restore may be on its way.
    if (PageGuard.broken && !StayOnStore.wanted(this)) {
      val app = applicationContext
      Handler(Looper.getMainLooper()).postDelayed({
        if (live == null && !StayOnStore.wanted(app)) PageGuard.endIfSafe(app, "VPN stopped")
      }, PAGE_CHECK_AFTER_STOP_MS)
    }
  }

  /**
   * Runs on the control thread. The sequence itself — pre-check, TUN
   * only when none is held, setRoute, and what to do when the route
   * does not come up — is StartSequence (pure, unit tested); this
   * supplies the Android and engine halves of each step.
   */
  private fun start(routeId: String?, gen: Int, reconnect: Boolean, origin: Origin, down: (String?) -> Unit): Outcome {
    val host = object : StartSequence.Host {
      override fun networkReady() = factsBeforeSearch(gen)
      override fun ensureEngine(): Int {
        val rc = try {
          DaalCoreBridge.ensureEngine(filesDir.absolutePath, cacheDir.absolutePath)
        } catch (t: Throwable) {
          // UnsatisfiedLinkError: a native library older than this class.
          Log.w(TAG, "start gen=$gen ensureEngine unavailable: ${t.javaClass.simpleName}")
          -1
        }
        if (rc != 0) Log.w(TAG, "start gen=$gen engine boot=${StayOn.bootFromCode(rc)} rc=$rc")
        // The engine is up in this process (perhaps only now): field test
        // status and process_start (§11.3). Returns at once.
        if (rc == 0) FieldTestFacts.processStart(applicationContext)
        return rc
      }
      override fun superseded() = generation.get() != gen
      override fun tunHeld() = tunStillHeld(gen)
      override fun lastGood() = lastGoodRouteId
      override fun setLastGood(routeId: String) { lastGoodRouteId = routeId }
      override fun registerProtect(): Int {
        // The protect callback runs on the binder thread the JNI hop
        // arrives on; calling VpnService.protect from there is fine per
        // Android docs.
        DaalCoreBridge.protectImpl = { fd -> protect(fd) }
        return DaalCoreBridge.registerProtectCallback()
      }
      override fun precheck(routeId: String) = this@DaalVpnService.precheck(routeId)
      override fun establishTun() = this@DaalVpnService.establishTun(gen)
      override fun retractRefresh() {
        try { DaalCoreBridge.setTunnelRefresh(false) } catch (_: Throwable) {}
      }
      override fun setRoute(routeId: String) = checkedSetRoute(routeId, gen)
      override fun connectAuto() = checkedConnectAuto(gen)
      override fun hold(verdict: String) = this@DaalVpnService.hold(gen)
      override fun engineView() = this@DaalVpnService.engineView()
      override fun routeIsUp(routeId: String) = this@DaalVpnService.routeIsUp(routeId, gen)
      override fun teardown(why: String) = teardownEngine("start gen=$gen: $why")
      override fun note(note: SwitchPolicy.SwitchNote?) { lastSwitch = note }
      override fun log(message: String) { Log.i(TAG, "start gen=$gen $message") }
    }
    val sequence = StartSequence(host)
    val outcome = if (routeId == null) sequence.runAuto(reconnect, origin) else sequence.run(routeId)
    down(sequence.downVerdict)
    return outcome
  }

  /**
   * Control thread. PH-24d: the TUN counts as held only while the
   * descriptor the engine holds is still the one built (TunCheck). One
   * that went stale is released here — tunnel refresh, route, TUN; not
   * the protect callback, which the start has just wired — so the start
   * builds a fresh one instead of handing the engine a route with
   * nothing behind it.
   */
  private fun tunStillHeld(gen: Int): Boolean {
    if (!tunUp) return false
    if (TunCheck.stillHeld(true, tunStamp, stampOf(tunFd))) return true
    val refreshRc = try { DaalCoreBridge.setTunnelRefresh(false) } catch (_: Throwable) { RC_THREW }
    val routeRc = try { DaalCoreBridge.clearRoute() } catch (_: Throwable) { RC_THREW }
    val tunRc = try { DaalCoreBridge.clearTunFd() } catch (_: Throwable) { RC_THREW }
    synchronized(lifecycleLock) {
      connected = false
      activeRouteId = null
    }
    lastGoodRouteId = null
    tunUp = false
    tunFd = -1
    tunStamp = null
    Log.w(
      TAG,
      "start gen=$gen the TUN held went stale; released it " +
        "(set_tunnel_refresh_rc=$refreshRc clear_route_rc=$routeRc clear_tun_fd_rc=$tunRc)",
    )
    return false
  }

  /**
   * What `fstat` says about descriptor [fd] now, through a duplicate
   * that is closed again at once (the engine owns [fd]); null when it is
   * closed or cannot be read.
   */
  private fun stampOf(fd: Int): TunCheck.Stamp? {
    if (fd < 0) return null
    return try {
      ParcelFileDescriptor.fromFd(fd).use { stampOf(it) }
    } catch (_: Throwable) {
      null
    }
  }

  private fun stampOf(pfd: ParcelFileDescriptor): TunCheck.Stamp? = try {
    val st = Os.fstat(pfd.fileDescriptor)
    TunCheck.Stamp(st.st_dev, st.st_ino, st.st_rdev)
  } catch (_: Throwable) {
    null
  }

  /**
   * Field test (§11.3 `vpn`) from a start's own steps: the origin is the
   * running start's. Returns at once; nothing without test mode.
   */
  private fun ftVpn(what: String, gen: Int, why: String) {
    val origin = startOrigin
    FieldTestFacts.vpn(this, what, gen, why, 0) { FieldTestFacts.originOf(origin, reconnect = false) }
  }

  /** The service's own reason, as a field-test word (never a route id). */
  private fun ftWhy(why: String): String = when (why) {
    "ACTION_START" -> "action_start"
    "ACTION_START while holding" -> "join_hold"
    "restore" -> "restore"
    "system start" -> "system_start"
    "retry" -> "retry"
    "network is back" -> "network_back"
    "ACTION_STOP" -> "action_stop"
    "onRevoke" -> "on_revoke"
    "onDestroy" -> "on_destroy"
    else -> "other"
  }

  /**
   * Control thread. Builds the TUN and hands it to the engine. Returns
   * null on success, else how the start ends.
   */
  private fun establishTun(gen: Int): Outcome? {
    fun superseded() = generation.get() != gen
    // addDisallowedApplication(self) is what keeps the engine's own
    // upstream sockets (sing-box outbounds to the relay) OUT of the
    // TUN. On Android the VPN captures every app's traffic INCLUDING
    // the VPN app's, so without this exclusion the engine's dial to
    // the relay loops back into the TUN. The pure-Go alternatives —
    // per-socket protect() bound to an auto-detected interface, or
    // net.Interfaces()/sysfs enumeration — are unusable here: the
    // untrusted-app SELinux domain denies netlink RTM_GETLINK,
    // /proc/net/*, and /sys/class/net alike, so the engine can never
    // learn an interface to bind to. Excluding our own package makes
    // the exclusion at the routing layer, needs no interface list,
    // and lets the engine dial normally (auto_detect_interface off).
    val builder = Builder()
      .setSession("Daal")
      .setMtu(1500)
      .addAddress("10.20.30.40", 32)
      .addRoute("0.0.0.0", 0)
      .addRoute("::", 0)
      .addDnsServer("1.1.1.1")
      .addDnsServer("9.9.9.9")
    try {
      builder.addDisallowedApplication(packageName)
    } catch (e: Throwable) {
      // NameNotFoundException is impossible for our own package, but a
      // failure here would silently loop traffic — fail the connect
      // loudly instead.
      Log.e(TAG, "start gen=$gen addDisallowedApplication(self) failed: ${e.message}")
      DaalCoreBridge.protectImpl = null
      ftVpn("establish_failed", gen, "disallow_self")
      return Outcome.DOWN
    }
    // We hold the ParcelFileDescriptor until the engine has accepted
    // ownership so that on rejection we can close it cleanly (avoids a
    // fd leak).
    val pfd: ParcelFileDescriptor = builder.establish()
      ?: run {
        Log.w(TAG, "start gen=$gen VpnService.Builder.establish() returned null (VPN permission lost?)")
        DaalCoreBridge.protectImpl = null
        ftVpn("establish_failed", gen, "establish_null")
        return Outcome.DOWN
      }
    if (superseded()) {
      // Superseded while the interface was being built: the engine has
      // seen nothing of this start yet.
      Log.i(TAG, "start gen=$gen superseded while the TUN was being built; closing it")
      try { pfd.close() } catch (_: Throwable) {}
      return Outcome.SUPERSEDED
    }

    // Hand the fd to the engine. Use ParcelFileDescriptor.getFd()
    // first so we can still close(pfd) if the engine rejects it;
    // on success we detach so the engine owns the lifetime.
    // Taken while this side still owns the descriptor; tunStillHeld
    // compares against it (PH-24d).
    val stamp = stampOf(pfd)
    val setRc = DaalCoreBridge.setTunFd(pfd.fd)
    Log.i(TAG, "start gen=$gen set_tun_fd_rc=$setRc")
    if (setRc < 0) {
      try { pfd.close() } catch (_: Throwable) {}
      DaalCoreBridge.protectImpl = null
      ftVpn("establish_failed", gen, "set_tun_fd")
      return Outcome.DOWN
    }
    // Engine accepted ownership; detach so close-on-pfd does not touch
    // the copy the engine now owns. It keeps that copy until
    // clearTunFd and gives each route's instance a duplicate, which is
    // why the next start can switch routes without a new TUN.
    tunFd = pfd.detachFd()
    tunStamp = stamp
    tunUp = true
    ftVpn("established", gen, "tun")
    return null
  }

  /**
   * Control thread. `engine_set_route`, marked so that a newer start
   * can tell this one is inside the connection check and cancel it
   * (SwitchPolicy.cancelStep). Returns the engine's code, or
   * RC_SUPERSEDED without calling the engine when this start is no
   * longer the newest request.
   */
  private fun checkedSetRoute(routeId: String, gen: Int): Int {
    val go = synchronized(cancelLock) {
      if (generation.get() != gen) {
        false
      } else {
        checkingGen = gen
        true
      }
    }
    if (!go) return RC_SUPERSEDED
    try {
      return DaalCoreBridge.setRoute(routeId)
    } finally {
      synchronized(cancelLock) { checkingGen = 0 }
    }
  }

  /**
   * Control thread. `engine_connect_auto`, marked exactly as
   * [checkedSetRoute] marks a setRoute: the engine's cancel
   * (clearRoute) abandons the whole search, including the connection
   * check in flight, so a stop or a newer start does not wait behind
   * it. Null when this start is no longer the newest request, when the
   * engine cannot be asked, or when it has no such call.
   */
  private fun checkedConnectAuto(gen: Int): SwitchPolicy.AutoResult? {
    val go = synchronized(cancelLock) {
      if (generation.get() != gen) {
        false
      } else {
        checkingGen = gen
        true
      }
    }
    if (!go) return null
    val raw = try {
      DaalCoreBridge.connectAuto()
    } catch (t: Throwable) {
      // UnsatisfiedLinkError included: a native library older than
      // this class.
      Log.w(TAG, "start gen=$gen automatic connect unavailable: ${t.javaClass.simpleName}")
      null
    } finally {
      synchronized(cancelLock) { checkingGen = 0 }
    } ?: return null
    return try {
      val o = JSONObject(raw)
      SwitchPolicy.AutoResult(
        connected = o.optBoolean("connected", false),
        routeId = o.optString("route_id", ""),
        verdict = o.optString("verdict", ""),
        tried = o.optInt("tried", 0),
        candidates = o.optInt("candidates", 0),
      )
    } catch (t: Throwable) {
      Log.w(TAG, "start gen=$gen automatic connect answer was not readable: ${t.javaClass.simpleName}")
      null
    }
  }

  /**
   * Control thread. Nothing is connected any more but the TUN stays
   * (see AUTOMATIC CONNECT): stop saying a route is up, and take the
   * engine's own fetches off a route that is gone. They fail closed
   * until a route is up again.
   */
  private fun hold(gen: Int) {
    val lost = synchronized(lifecycleLock) {
      if (generation.get() != gen) {
        true
      } else {
        connected = false
        activeRouteId = null
        inHold = true
        false
      }
    }
    if (lost) return
    lastGoodRouteId = null
    try { DaalCoreBridge.setTunnelRefresh(false) } catch (_: Throwable) {}
    mainHandler.post {
      if (generation.get() == gen && !connected) {
        try { promoteToForeground(noteHolding()) } catch (_: Throwable) {}
      }
    }
  }

  // ---------------------------------------------------------------
  // The network under the tunnel (see the class comment).
  // ---------------------------------------------------------------

  /**
   * Main thread. Idempotent: a switch or a retry finds it running.
   *
   * Returns a latch that opens when the FIRST facts have been handed to
   * the engine, when Android could describe the default network right
   * here (it usually can); null otherwise.
   */
  private fun startNetworkWatch(): CountDownLatch? {
    if (netCallback != null) return null
    val cm = try {
      getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
    } catch (_: Throwable) {
      null
    }
    if (cm == null) {
      Log.w(TAG, "network: no ConnectivityManager; the engine is not told about the network")
      return null
    }
    val cb = object : ConnectivityManager.NetworkCallback() {
      override fun onAvailable(network: Network) {
        Log.i(TAG, "network: event available")
        netEvent(netWatch.available(network.networkHandle, netNow()))
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
          // Before Android 8 the two descriptions below are not
          // promised to follow by themselves; ask once.
          try {
            cm.getNetworkCapabilities(network)?.let { onCapabilitiesChanged(network, it) }
            cm.getLinkProperties(network)?.let { onLinkPropertiesChanged(network, it) }
          } catch (_: Throwable) {}
        }
      }

      override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
        netEvent(netWatch.capabilities(network.networkHandle, capsOf(caps), netNow()))
        // Field test (§11.3 `net`): returns at once; nothing without test mode.
        FieldTestFacts.net(applicationContext, network)
      }

      override fun onLinkPropertiesChanged(network: Network, link: LinkProperties) {
        netEvent(netWatch.link(network.networkHandle, linkOf(link), netNow()))
        LinkResolvers.link(LinkResolvers.SERVICE, network, link)
        FieldTestFacts.net(applicationContext, network)
      }

      override fun onLost(network: Network) {
        Log.i(TAG, "network: event lost")
        netEvent(netWatch.lost(network.networkHandle, netNow()))
        FieldTestFacts.net(applicationContext, null)
        // Not "[]" outright: the app reports too (LinkResolvers), and a
        // lost for a network that is no longer the current one must not
        // wipe the list just set (ResolverGate).
        LinkResolvers.lost(LinkResolvers.SERVICE, network)
      }
    }
    try {
      // Opened when facts first reach the engine (sendNetwork); a search
      // waits on it, bounded (factsBeforeSearch).
      factsIn = CountDownLatch(1)
      // Android calls nothing back when there is no network at all, so
      // whether one exists is asked once, before listening.
      val active = cm.activeNetwork
      val has = active != null
      lastNetFacts = null
      lastNetRetryAt = 0L
      // What Android already knows about it, asked once: the callbacks
      // say the same a moment later, by way of two more threads, and
      // the connect must not start before the engine has been told.
      var first: NetworkWatch.Facts? = null
      if (active != null) {
        val caps = try { cm.getNetworkCapabilities(active)?.let { capsOf(it) } } catch (_: Throwable) { null }
        val lp = try { cm.getLinkProperties(active) } catch (_: Throwable) { null }
        val link = lp?.let { try { linkOf(it) } catch (_: Throwable) { null } }
        // Never the tunnel's own servers: the active network can be a VPN.
        if (lp != null && caps != null && !caps.vpn) LinkResolvers.link(LinkResolvers.SERVICE, active, lp)
        first = netWatch.startDescribed(active.networkHandle, caps, link, netNow())
        netEvent(netWatch.nextIn(netNow()))
      } else {
        netEvent(netWatch.start(false, netNow()))
        first = netWatch.due(netNow())
      }
      // NOT the default-network callback. Seen on a phone (Android 16,
      // 2026-11-19): once the tunnel is up Android satisfies this
      // app's default request with the app's OWN VPN network, although
      // the package is excluded from it, and Wi-Fi -> mobile data
      // underneath was never called back. So the network is asked for
      // by what it is: internet, and not a VPN (the builder's default
      // capabilities already say NOT_VPN; it is stated all the same).
      val wanted = NetworkRequest.Builder()
        .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
        .build()
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
        // The single best such network, as the default would be.
        cm.registerBestMatchingNetworkCallback(wanted, cb, mainHandler)
      } else {
        // Before Android 12: every such network calls back. With one
        // at a time (the usual case) that is the same; with Wi-Fi and
        // mobile data both held up, the one that spoke last is taken.
        cm.registerNetworkCallback(wanted, cb)
      }
      netCallback = cb
      reportingNetwork = true
      Log.i(TAG, "network: watching (a default network ${if (has) "exists" else "does not exist"}; described at once=${first != null})")
      val facts = first ?: return null
      val latch = CountDownLatch(1)
      network.execute {
        try {
          sendNetwork(facts)
        } finally {
          latch.countDown()
        }
      }
      return latch
    } catch (t: Throwable) {
      // SecurityException without ACCESS_NETWORK_STATE in the merged
      // manifest; RuntimeException past the system's callback limit.
      netWatch.stop()
      mainHandler.removeCallbacks(netFlush)
      factsIn?.countDown()
      factsIn = null
      Log.w(TAG, "network: could not watch: ${t.javaClass.simpleName}; the engine is not told about the network")
      return null
    }
  }

  /** Main thread. Idempotent. */
  private fun stopNetworkWatch() {
    val cb = netCallback ?: return
    netCallback = null
    reportingNetwork = false
    // Field test: what the callback last named is no longer followed.
    FieldTestFacts.unwatched(applicationContext)
    netWatch.stop()
    mainHandler.removeCallbacks(netFlush)
    factsIn?.countDown()
    factsIn = null
    lastNetFacts = null
    LinkResolvers.detach(LinkResolvers.SERVICE)
    try {
      (getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager)?.unregisterNetworkCallback(cb)
    } catch (_: Throwable) {}
    Log.i(TAG, "network: no longer watching")
  }

  private fun netNow() = SystemClock.elapsedRealtime()

  /**
   * Control thread, once the engine is up and before it chooses (F17).
   * In a process no activity ran in, the watch's first report reached
   * an engine that was not loaded yet (engine_rc=-1) and was only
   * repeated after NetworkWatch.RETRY_MS, so the search began on no
   * network, without what this phone learned here (wave 9 home session:
   * a restore and a boot dialled given-back addresses before the
   * standby that had carried on this Wi-Fi, and the late report then
   * dropped the pass's connections as a network change). The report is
   * sent again now, and the search waits for the engine to have one,
   * bounded by NetworkWatch.SEARCH_FACTS_WAIT_MS. No wait when the
   * watch could not start, or once facts have reached the engine.
   */
  private fun factsBeforeSearch(gen: Int) {
    netWatch.engineReady(netNow())?.let { f ->
      Log.i(TAG, "network: the engine is up; telling it again (start gen=$gen)")
      network.execute { sendNetwork(f) }
    }
    val latch = factsIn ?: return
    try {
      if (!latch.await(NetworkWatch.SEARCH_FACTS_WAIT_MS, TimeUnit.MILLISECONDS)) {
        Log.w(TAG, "network: the engine had no report when start gen=$gen began its search")
      }
    } catch (_: InterruptedException) {
      Thread.currentThread().interrupt()
    }
  }

  /** Any thread. [delayMs] is what a [NetworkWatch] call answered. */
  private fun netEvent(delayMs: Long?) {
    if (delayMs == null) return
    mainHandler.removeCallbacks(netFlush)
    mainHandler.postDelayed(netFlush, delayMs)
  }

  /** Main thread. */
  private fun flushNetwork() {
    if (netCallback == null) return
    val facts = netWatch.due(netNow())
    if (facts != null) network.execute { sendNetwork(facts) }
    netEvent(netWatch.nextIn(netNow()))
  }

  /**
   * `network` thread. One engine call. The log line carries the kind
   * and the two flags; of the id only whether there is one.
   */
  private fun sendNetwork(facts: NetworkWatch.Facts) {
    if (!reportingNetwork) return
    val rc = try {
      DaalCoreBridge.networkFacts(facts.kind, facts.id, facts.validated, facts.metered)
    } catch (t: Throwable) {
      RC_THREW
    }
    Log.i(
      TAG,
      "network: kind=${facts.kind} validated=${facts.validated} metered=${facts.metered} " +
        "id=${if (facts.id.isEmpty()) "none" else "set"} engine_rc=$rc",
    )
    netEvent(netWatch.delivered(facts, rc >= 0, netNow()))
    if (rc < 0) return
    factsIn?.countDown()
    val before = lastNetFacts
    lastNetFacts = facts
    engineNetFacts = facts
    val gen = generation.get()
    // Only a search the service itself would start: an automatic
    // connect in charge, the interface held, nothing connected, and no
    // start queued or running (a pass in flight is not replaced).
    fun idleHolding() =
      generation.get() == gen && isHolding() && finishedStartGen == lastStartGen
    if (!idleHolding()) return
    val now = netNow()
    val retry = NetworkWatch.retryNow(true, before, facts, now - lastNetRetryAt)
    if (retry) lastNetRetryAt = now
    mainHandler.post {
      if (!idleHolding()) return@post
      if (retry) {
        Log.i(TAG, "network: a network to try while holding; searching now (after gen=$gen)")
        beginStart(null, reconnect = true, attempt = 1, why = "network is back")
      } else {
        // Still holding: say whether it is the phone that has no network.
        try { promoteToForeground(noteHolding()) } catch (_: Throwable) {}
      }
    }
  }

  private fun capsOf(caps: NetworkCapabilities): NetworkWatch.Caps {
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
      operator = if (cellular) simOperator() else "",
    )
  }

  /**
   * The operator code of the SIM that carries mobile data (digits; ""
   * when it cannot be read). Needs no permission. It is the SIM's
   * operator, not the tower's, so it does not change while roaming.
   */
  private fun simOperator(): String = try {
    var tm = getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
    val sub = SubscriptionManager.getDefaultDataSubscriptionId()
    if (tm != null && sub != SubscriptionManager.INVALID_SUBSCRIPTION_ID) tm = tm.createForSubscriptionId(sub)
    tm?.simOperator.orEmpty()
  } catch (_: Throwable) {
    ""
  }

  // The link's DNS servers go to the engine through LinkResolvers (the
  // app reports them too, with no service running; ResolverGate decides
  // which list the engine holds when both speak).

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

  /**
   * Any thread. Queue one look at the engine's own state on the control
   * thread, if an automatic connect is in charge and none is queued.
   */
  private fun queueFollow() {
    if (!autoMode) return
    if (!followQueued.compareAndSet(false, true)) return
    control.execute {
      try {
        followOnce()
      } catch (t: Throwable) {
        Log.w(TAG, "follow threw: ${t.javaClass.simpleName}")
      } finally {
        followQueued.set(false)
      }
    }
  }

  /**
   * Control thread. While the engine's automatic connect is in charge
   * it may have moved to another route, or run out of routes, since the
   * last look. Does nothing unless the newest request is an automatic
   * start that has finished and still holds its TUN — a start in flight
   * or a stop decides for itself.
   */
  private fun followOnce() {
    val gen = generation.get()
    if (!autoMode || gen != lastStartGen || finishedStartGen != gen || !tunUp) return
    when (val f = SwitchPolicy.follow(activeRouteId, engineView())) {
      SwitchPolicy.Follow.None -> {}
      is SwitchPolicy.Follow.Moved -> {
        val was = activeRouteId
        val lost = synchronized(lifecycleLock) {
          if (generation.get() != gen) {
            true
          } else {
            activeRouteId = f.routeId
            connected = true
            false
          }
        }
        if (lost) return
        lastGoodRouteId = f.routeId
        // Whatever an earlier attempt left to explain is over.
        lastSwitch = null
        // The engine's own fetches rode the instance that is gone; the
        // new instance has its own inlet. Fail-closed if this fails.
        val refreshRc = try { DaalCoreBridge.setTunnelRefresh(true) } catch (_: Throwable) { RC_THREW }
        Log.i(
          TAG,
          "auto: the engine moved by itself from=${was ?: "-"} to=${f.routeId} " +
            "why=${if (f.faster) "faster" else "not_carrying"} " +
            "set_tunnel_refresh_rc=$refreshRc (gen=$gen)",
        )
        mainHandler.post {
          if (generation.get() == gen && connected) {
            try { promoteToForeground(noteActive(null)) } catch (_: Throwable) {}
          }
        }
      }
      is SwitchPolicy.Follow.Lost -> {
        // Already holding: a retry is scheduled.
        if (!connected) return
        val verdict = f.verdict.ifEmpty { "all_failed" }
        Log.i(TAG, "auto: the engine ran out of routes (verdict=$verdict) on=${activeRouteId ?: "-"}; keeping the TUN closed (gen=$gen)")
        hold(gen)
        lastSwitch = SwitchPolicy.describeAutoFailure(null, verdict)
        scheduleRetry(gen, 1)
      }
    }
  }

  /**
   * Control thread. The engine is carrying [routeId]; make the service
   * say so, unless a stop or a newer start arrived meanwhile.
   */
  private fun routeIsUp(routeId: String, gen: Int): Outcome {
    fun superseded() = generation.get() != gen
    // Decided under the lock a stop takes; acted on outside it, so the
    // main thread never waits on an engine call.
    val lost = synchronized(lifecycleLock) {
      if (superseded()) {
        true
      } else {
        activeRouteId = routeId
        connected = true
        false
      }
    }
    if (lost) {
      Log.i(TAG, "start gen=$gen superseded just after route=$routeId came up; leaving the rest to the newer request")
      return Outcome.SUPERSEDED
    }

    // Put the engine's OWN fetches on the tunnel, before anything
    // starts asking for them.
    //
    // setRoute returning 0 means the in-process sing-box instance
    // started, which means it has already bound every inbound in its
    // config — including the loopback SOCKS5 refresh inlet. Only then
    // does the engine publish that inlet, and only then does this call
    // succeed. So the listener provably exists before the refresher is
    // ever handed a dialer that points at it; there is no window in
    // which a due refresh dials a dead port.
    //
    // A failure here is NOT fatal to the connection: the tunnel works
    // either way, and the engine's fetches stay fail-closed
    // (refresh.ErrTunnelRequired) rather than falling back to a direct
    // dial from the user's real address. Losing scheduled refresh is a
    // degradation; leaking the address is not one we take. Log it and
    // carry on.
    val refreshRc = try {
      DaalCoreBridge.setTunnelRefresh(true)
    } catch (e: Throwable) {
      Log.e(TAG, "engine_set_tunnel_refresh threw: ${e.message}")
      -1
    }
    if (refreshRc < 0) {
      Log.w(
        TAG,
        "start gen=$gen set_tunnel_refresh_rc=$refreshRc; scheduled refresh " +
          "stays disabled for this session (fail-closed, not direct-dial)",
      )
    } else {
      Log.i(TAG, "start gen=$gen set_tunnel_refresh_rc=$refreshRc")
    }

    // Now start ticking (a no-op when the pump is already running, as
    // on a switch). The pump comes last on purpose: a tick that finds
    // work due dispatches refreshes inline, and the step above is what
    // decides whether those can go anywhere at all. Under the lock, and
    // only if no stop has arrived: a stop stops the pump under the same
    // lock, so it can never be started after one. (A stop that arrived
    // since has queued its teardown behind this start, on this thread;
    // it undoes all of this next.)
    synchronized(lifecycleLock) {
      if (!superseded()) startSchedulerPump()
    }
    // The notification was set to the route that was asked for; it may
    // not be the route that is up. In automatic mode it names none: the
    // engine may change route without telling anyone.
    mainHandler.post {
      if (generation.get() == gen && connected) {
        try {
          promoteToForeground(noteActive(if (autoMode) null else routeId))
        } catch (t: Throwable) {
          Log.w(TAG, "could not update the notification: ${t.javaClass.simpleName}")
        }
      }
    }
    return Outcome.UP
  }

  /** `engine_route_precheck`, or null when it cannot be asked. */
  private fun precheck(routeId: String): SwitchPolicy.EngineView? {
    val raw = try {
      DaalCoreBridge.routePrecheck(routeId)
    } catch (t: Throwable) {
      Log.w(TAG, "route pre-check unavailable: ${t.javaClass.simpleName}")
      null
    } ?: return null
    return try {
      val o = JSONObject(raw)
      SwitchPolicy.EngineView(
        activeRoute = if (o.isNull("active_route")) null else o.optString("active_route", ""),
        routeRunning = null,
        refusedCode = o.optString("refused", ""),
        refusedRoute = routeId,
        failedCategory = "",
      )
    } catch (t: Throwable) {
      Log.w(TAG, "route pre-check answer was not readable: ${t.javaClass.simpleName}")
      null
    }
  }

  /** What the engine says about the connection now, or null. */
  private fun engineView(): SwitchPolicy.EngineView? {
    val raw = try {
      DaalCoreBridge.engineState()
    } catch (t: Throwable) {
      Log.w(TAG, "engine state unavailable: ${t.javaClass.simpleName}")
      null
    } ?: return null
    return try {
      val o = JSONObject(raw)
      SwitchPolicy.EngineView(
        activeRoute = if (o.isNull("active_route")) null else o.optString("active_route", ""),
        routeRunning = if (o.isNull("route_running")) null else o.optBoolean("route_running"),
        refusedCode = o.optString("connect_refused", ""),
        refusedRoute = o.optString("connect_refused_route", ""),
        failedCategory = o.optString("route_check_category", ""),
        autoMode = if (o.isNull("auto_mode")) null else o.optBoolean("auto_mode"),
        autoState = o.optString("auto_state", ""),
        autoVerdict = o.optString("auto_verdict", ""),
        switchBackRoute = o.optString("switch_back_route", ""),
        switchBackCategory = o.optString("switch_back_category", ""),
        switchBackRestored = if (o.isNull("switch_back_restored")) null else o.optBoolean("switch_back_restored"),
      )
    } catch (t: Throwable) {
      Log.w(TAG, "engine state was not readable: ${t.javaClass.simpleName}")
      null
    }
  }

  /**
   * Main thread (ACTION_STOP, onRevoke, onDestroy). Returns at once:
   * supersedes any start, stops the pump, cancels a connection check in
   * flight, and queues the engine teardown behind whatever the control
   * thread is doing. Safe to call any number of times.
   */
  private fun requestStop(why: String, stop: StayOn.Stop) {
    // The wish to be connected: a Disconnect or another VPN ends it; the
    // service being destroyed does not (that is the kill F17 is about).
    val wanted = StayOnStore.wanted(this)
    val stillWanted = StayOn.afterStop(stop, wanted)
    if (stillWanted != wanted) StayOnStore.setWanted(this, stillWanted)
    val pendingStart: Int
    val gen: Int
    synchronized(lifecycleLock) {
      gen = generation.incrementAndGet()
      pendingStart = lastStartGen
      // The person (or the system) is taking the connection down: the
      // engine's automatic connect is no longer followed or retried.
      autoMode = false
      inHold = false
      // Before the dialer is retracted (in teardownEngine), as always.
      stopSchedulerPump()
    }
    // requestStop runs on the main thread, where the watch lives.
    stopNetworkWatch()
    val inFlight = finishedStartGen < pendingStart
    FieldTestFacts.vpn(this, if (stop == StayOn.Stop.REVOKE) "revoke" else "stop", gen, ftWhy(why), 0) {
      if (stop == StayOn.Stop.PERSON) "user" else "other"
    }
    Log.i(
      TAG,
      "stop requested ($why) gen=$gen connected=$connected on=${activeRouteId ?: "-"}" +
        if (inFlight) " — supersedes start gen=$pendingStart still in flight" else "",
    )
    // The person asked to disconnect: an older note about a switch that
    // did not take has nothing left to explain.
    lastSwitch = null
    if (inFlight) {
      // A start is queued or running and may be inside the engine's
      // connection check; the teardown below is queued BEHIND it.
      cancelInFlight(pendingStart, stopping = true)
    }
    stops.queued()
    control.execute {
      try {
        teardownEngine("stop gen=$gen ($why)")
      } finally {
        stops.done()
      }
    }
    stopForeground(STOP_FOREGROUND_REMOVE)
  }

  /**
   * Cancels the start numbered [pendingStart] from a short-lived thread
   * of its own, so that whoever superseded it (a stop on the main
   * thread, a newer start queued behind it on the control thread) does
   * not wait for its connection check. The engine's cancel is
   * clearRoute; when it may be called is SwitchPolicy.cancelStep. The
   * loop ends the moment that start has finished (starts run in order
   * on one thread, so "finished" is a number), and is bounded
   * regardless.
   */
  private fun cancelInFlight(pendingStart: Int, stopping: Boolean) {
    val t = Thread {
      var waited = 0L
      var cancels = 0
      var finished = false
      while (waited < CANCEL_MAX_MS) {
        val step = synchronized(cancelLock) {
          val s = SwitchPolicy.cancelStep(stopping, pendingStart, finishedStartGen, checkingGen)
          if (s == SwitchPolicy.CancelStep.CANCEL) {
            try { DaalCoreBridge.clearRoute() } catch (_: Throwable) {}
            cancels++
          }
          s
        }
        if (step == SwitchPolicy.CancelStep.DONE) {
          finished = true
          break
        }
        try { Thread.sleep(CANCEL_POLL_MS) } catch (_: InterruptedException) { break }
        waited += CANCEL_POLL_MS
      }
      Log.i(
        TAG,
        "cancel of start gen=$pendingStart ended: finished=$finished clear_route_calls=$cancels " +
          "waited_ms=$waited by=${if (stopping) "stop" else "newer start"}",
      )
    }
    t.name = "daal-vpn-cancel"
    t.isDaemon = true
    t.start()
  }

  /**
   * Control thread only (never under lifecycleLock: the main thread
   * takes that lock and must not wait on the engine). Idempotent: on an
   * engine that is already down every call below is a no-op.
   */
  private fun teardownEngine(why: String) {
    val wasOn = activeRouteId
    val hadTun = tunUp
    connected = false
    activeRouteId = null
    lastGoodRouteId = null
    tunUp = false
    tunFd = -1
    tunStamp = null
    // Retract the tunnel dialer BEFORE the route (and with it the
    // loopback inlet) goes away, so no in-flight or newly-started fetch
    // can be handed a dialer pointing at a listener that is already
    // closing. The engine clears the same state itself when the driver
    // stops — this is belt and braces, and it makes the ordering
    // readable from the host side, which is where the mistake would be
    // made.
    val refreshRc = try { DaalCoreBridge.setTunnelRefresh(false) } catch (_: Throwable) { RC_THREW }
    val routeRc = try { DaalCoreBridge.clearRoute() } catch (_: Throwable) { RC_THREW }
    val tunRc = try { DaalCoreBridge.clearTunFd() } catch (_: Throwable) { RC_THREW }
    DaalCoreBridge.protectImpl = null
    Log.i(
      TAG,
      "teardown ($why): was_on=${wasOn ?: "-"} tun_held=$hadTun " +
        "set_tunnel_refresh_rc=$refreshRc clear_route_rc=$routeRc clear_tun_fd_rc=$tunRc",
    )
  }

  /**
   * The mobile scheduler pump.
   *
   * The engine's scheduler is host-driven: nothing inside libdaalcore
   * calls scheduler.Tick on its own, so subscription refresh,
   * revocation refresh, bootstrap refresh, the hour-rollover budget
   * reset and burn-pressure auto-promotion into lifeline-strict all
   * happen exactly as often as some host asks for them. Desktop has
   * driven a 60 s thread since D-2.1 (src-tauri/src/lib.rs). Android
   * had no driver it could rely on, so on the one platform where all
   * four transports are field-proven, nothing scheduled ever fired
   * with any dependability.
   *
   * MECHANISM CHOSEN: a single-thread ScheduledExecutorService owned by
   * this foreground service, at a fixed *delay* of 60 s, plus one
   * immediate tick at tunnel-up. Rationale, against the four things
   * that actually decide this on Android:
   *
   *  - Backgrounded. A bare thread in the activity's process — which is
   *    what the Tauri shell's setup() thread is, and it runs here too —
   *    stops being scheduled the moment the process is cached: since
   *    Android 12 the cached-app freezer SIGSTOPs cached processes, and
   *    the LMK reclaims them first. Tying the pump to the foreground
   *    service instead means it runs exactly while the process is
   *    exempt from both. This is the whole reason the desktop pattern
   *    could not simply be copied.
   *
   *  - Doze. Doze defers alarms, jobs and network for *idle apps*; it
   *    does not suspend the threads of a process hosting a foreground
   *    service. So the pump keeps firing with the screen off, which is
   *    when a refresh is cheapest and when burn-pressure most needs to
   *    be able to promote without a human present. We hold no wakelock
   *    of our own: if the SoC suspends, ticks simply land late, and
   *    late is fine — every action is cadence-gated on a persisted
   *    stamp, so a tick is a no-op unless something is genuinely due.
   *
   *  - Battery. A tick with nothing due is a handful of SQLite reads on
   *    an already-open database and zero packets, on a process that is
   *    already awake running a VPN tunnel. The tunnel dominates by
   *    orders of magnitude. Fixed *delay* (not fixed rate) so a slow
   *    tick can never produce a catch-up burst.
   *
   *  - Tunnel down. The pump deliberately does not run, and the reason
   *    is battery/uselessness plus the fingerprint note below — not a
   *    claim that ticking with the tunnel UP is leak-free. The
   *    tunnel-down window is covered instead by (a) the Tauri shell's
   *    60 s thread, which lives in THIS SAME PROCESS (the service has
   *    no android:process attribute) and so keeps running whenever the
   *    process is alive, and (b) the immediate tick at tunnel-up.
   *
   * REFRESH EGRESS — WHERE A TICK'S PACKETS ACTUALLY GO.
   *
   * start() calls builder.addDisallowedApplication(packageName), which
   * by design keeps every socket owned by this app's UID — including
   * the Go engine's — OUT of the TUN. That exclusion is load-bearing:
   * without it the engine's dial to the relay loops back into its own
   * tunnel. It also means a plain socket from this process does not
   * ride the tunnel, so for a long time a due subscription / revocation
   * / bootstrap refresh was fetched over the censored network from the
   * user's real IP while the UI said "connected". Wave 1 stopped that
   * by refusing the fetch outright (refresh.ErrTunnelRequired) — never
   * by dialling direct — which left everything scheduled inert while
   * connected.
   *
   * Wave 2 restores the capability instead of the leak: the engine's
   * generated sing-box config now carries a loopback SOCKS5 inbound
   * whose traffic route.final sends to the active outbound, and start()
   * calls DaalCoreBridge.setTunnelRefresh(true) — AFTER setRoute
   * succeeds, so the listener is provably bound first — which installs
   * a tunnel-aware dialer inside the engine. A tick's refreshes then
   * leave the device over the relay and the audit records
   * `via_tunnel:true`.
   *
   * All THREE scheduled kinds are covered, which took two goes to get
   * right: subscription and revocation read the dialer through
   * refresh.Refresher, and bootstrap through abi.bootstrapDialer, which
   * until the Wave 2 repair pass returned a direct dialer
   * unconditionally — so KindBootstrap kept egressing in the clear on
   * its 24 h cadence, from this very pump, for a whole wave. If you add
   * a fourth kind, make its dialer ask refresh.TunnelRequired() too.
   *
   * Two properties to preserve when adding to the tick:
   *   1. If setTunnelRefresh failed (logged, non-fatal), the engine is
   *      still fail-closed, NOT direct-dialling. A tick is then a
   *      no-op for anything network-shaped. Do not "helpfully" add a
   *      direct-dial fallback anywhere.
   *   2. The pump starts after step 5 and stops before the dialer is
   *      retracted in teardownEngine(). Keep that order.
   *
   * REJECTED:
   *
   *  - WorkManager / JobScheduler periodic work. The right tool for
   *    "run every 15 minutes even if the app is dead" — but the engine
   *    is loaded and initialized by the Tauri activity's run(), so in a
   *    worker-only process start the JNI bridge has no engine and the
   *    tick is a guaranteed no-op. It would need a headless engine-init
   *    path first (worth doing; it is not Wave 1), and it would add an
   *    androidx.work dependency to a module that has three. It would
   *    also put periodic un-tunnelled network on a fixed cadence, which
   *    is the fingerprint objection above with a scheduler attached.
   *    (Since F17 the headless path exists — DaalCoreBridge.ensureEngine
   *    — and a JobScheduler job, StayOnJob, runs every 15 minutes. It
   *    only restarts this service when the person wants to be
   *    connected; it ticks nothing and makes no network call itself.)
   *
   *  - AlarmManager setExactAndAllowWhileIdle. Needs SCHEDULE_EXACT_ALARM
   *    / USE_EXACT_ALARM on Android 12+ — a user-visible, Play-scrutinised
   *    permission on an app whose whole posture is to look boring — and
   *    it wakes the device out of Doze to buy precision the scheduler
   *    does not want.
   *
   *  - Tick-on-resume only. Fires exactly when the user is looking at
   *    the app, which is when the manual refresh button already works,
   *    and never when they are not — leaving background auto-promotion,
   *    the one behaviour that exists to act without the user, unable to
   *    act without the user.
   *
   * TRADE-OFF ACCEPTED: with the app killed and the tunnel down,
   * nothing ticks until the user opens the app or connects. Closing
   * that needs headless engine init, not a different timer.
   */
  private fun startSchedulerPump() {
    if (schedulerPump != null) return
    val pump = Executors.newSingleThreadScheduledExecutor { r ->
      Thread(r, "daal-scheduler-pump").apply { isDaemon = true }
    }
    schedulerPump = pump
    // Zero initial delay: tunnel-up is the first moment a refresh that
    // has been failing offline can succeed.
    pump.scheduleWithFixedDelay({
      try {
        val rc = DaalCoreBridge.schedulerTick()
        // -1 means "engine not initialized yet" far more often than it
        // means "a refresh failed" — the engine itself treats a missed
        // tick as costing at most one cadence period — so this is
        // debug-level, not a warning that would train us to ignore it.
        if (rc < 0) Log.d(TAG, "scheduler tick returned $rc")
      } catch (t: Throwable) {
        // A throw here would kill the executor thread silently and
        // stop every future tick with no other symptom.
        Log.w(TAG, "scheduler tick threw: ${t.message}")
      }
    }, 0L, TICK_SECONDS, TimeUnit.SECONDS)
    // The follower (see AUTOMATIC CONNECT). It only queues a look on
    // the control thread, and only while an automatic connect is in
    // charge; it shares this executor, so a tick that is inside a slow
    // refresh delays it — the page's own vpnStatus polls do not wait
    // for it (pokeFollow).
    pump.scheduleWithFixedDelay({
      try { queueFollow() } catch (_: Throwable) {}
    }, FOLLOW_SECONDS, FOLLOW_SECONDS, TimeUnit.SECONDS)
  }

  private fun stopSchedulerPump() {
    // shutdownNow, not shutdown: requestStop() runs on the main thread
    // and must not block behind an in-flight tick that is inside a 15 s
    // network refresh. The engine's tick is safe to abandon — it drops
    // overlapping/late ticks by design.
    schedulerPump?.shutdownNow()
    schedulerPump = null
  }

  /**
   * Notification text for a connected tunnel; names no route when
   * [routeId] is null. While the engine's automatic connect is in
   * charge it is always null — the engine may change route by itself,
   * for a route that stopped carrying or for a faster one, and a
   * notification that names none is true before and after.
   *
   * A route of a second relay's file is stored under a namespaced key
   * ("<16 hex>/r1", core/trust route_ids.go); only its id in the file
   * ("r1") is shown.
   */
  private fun noteActive(routeId: String?): String =
    if (routeId.isNullOrEmpty()) {
      getString(R.string.daal_vpn_note_active)
    } else {
      getString(R.string.daal_vpn_note_active_route, routeId.substringAfterLast('/'))
    }

  /**
   * Notification text while nothing is connected behind the interface:
   * that the phone itself has no network, when the phone says so, else
   * that Daal is reconnecting.
   */
  private fun noteHolding(): String =
    getString(
      if (NetworkWatch.noNetwork(lastNetFacts)) {
        R.string.daal_vpn_note_waiting_for_network
      } else {
        R.string.daal_vpn_note_reconnecting
      },
    )

  private fun promoteToForeground(text: String) {
    ensureChannel()
    val tapIntent = packageManager.getLaunchIntentForPackage(packageName)
    val pi = if (tapIntent != null) {
      PendingIntent.getActivity(
        this, 0, tapIntent,
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
      )
    } else null
    val notif: Notification = NotificationCompat.Builder(this, CHANNEL_ID)
      .setSmallIcon(android.R.drawable.ic_lock_lock)
      .setContentTitle(getString(R.string.daal_vpn_title))
      .setContentText(text)
      // The no-network line is longer than one row.
      .setStyle(NotificationCompat.BigTextStyle().bigText(text))
      .setOngoing(true)
      .setContentIntent(pi)
      .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
      .build()
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
      startForeground(
        NOTIFICATION_ID, notif,
        android.content.pm.ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
      )
    } else {
      startForeground(NOTIFICATION_ID, notif)
    }
  }

  private fun ensureChannel() {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
    val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    if (nm.getNotificationChannel(CHANNEL_ID) != null) return
    val ch = NotificationChannel(
      CHANNEL_ID,
      getString(R.string.daal_vpn_channel_name),
      NotificationManager.IMPORTANCE_LOW,
    )
    ch.description = getString(R.string.daal_vpn_channel_description)
    nm.createNotificationChannel(ch)
  }

  companion object {
    const val ACTION_START = "org.daal.desktop.vpn.START"
    const val ACTION_STOP = "org.daal.desktop.vpn.STOP"
    /** An unattended start after a kill: StayOnJob, StayOnReceiver (F17). */
    const val ACTION_RESTORE = "org.daal.desktop.vpn.RESTORE"
    const val EXTRA_ROUTE_ID = "route_id"
    const val NOTIFICATION_ID = 0xDAA1
    const val CHANNEL_ID = "daal.vpn"

    // Matches the desktop shell's 60 s cadence (src-tauri/src/lib.rs).
    // It is a floor on responsiveness, not a period: scheduler.Plan
    // decides what is actually due, and the shortest cadence it can be
    // asked for (a subscription's ProfileUpdateMin) is minutes.
    private const val TICK_SECONDS = 60L

    // How often the service looks at where the engine's automatic
    // connect is (it also looks whenever the page asks for vpnStatus).
    private const val FOLLOW_SECONDS = 10L

    private const val TAG = "DaalVpnService"

    // How often a stop repeats the engine's cancel while a start is in
    // flight, and for how long at most (longer than any connection
    // check the engine makes on a route that is not tor).
    private const val CANCEL_POLL_MS = 100L

    /** After a stop, how long before a broken-page process may end (PageGuard). */
    private const val PAGE_CHECK_AFTER_STOP_MS = 1_500L
    private const val CANCEL_MAX_MS = 60_000L

    // How often, and for how long at most, vpnStop waits for the stop's
    // engine teardown before it answers (awaitStopped). The teardown is
    // three quick engine calls; a start in flight is cancelled first.
    private const val STOP_POLL_MS = 25L
    const val STOP_WAIT_MS = 4_000L

    // Not engine return codes: this side's own, for the log.
    private const val RC_SUPERSEDED = -2
    private const val RC_THREW = -3

    @Volatile private var connected: Boolean = false
    @Volatile private var activeRouteId: String? = null

    /**
     * CONTROL THREAD ONLY. True while the engine holds a TUN this
     * service established and has not released (clearTunFd). A start
     * that finds it true is a switch and builds no new TUN.
     */
    @Volatile private var tunUp: Boolean = false

    /**
     * CONTROL THREAD ONLY. The TUN's descriptor as handed to the engine
     * (which owns it), and what fstat said about it then; -1 / null
     * while no TUN is held. See tunStillHeld (PH-24d).
     */
    @Volatile private var tunFd: Int = -1
    @Volatile private var tunStamp: TunCheck.Stamp? = null

    /** Who asked for the newest start; its retries carry it on. */
    @Volatile private var startOrigin: Origin = Origin.PERSON

    /**
     * CONTROL THREAD ONLY. The route that last passed its connection
     * check on the TUN held — what a failed switch stays on or goes
     * back to. Null when nothing has connected since the TUN was built.
     */
    private var lastGoodRouteId: String? = null

    /**
     * The generation of the start that is inside `engine_set_route`
     * right now, 0 when none is. Written under cancelLock.
     */
    @Volatile private var checkingGen: Int = 0

    /**
     * True while the engine's automatic connect is in charge: from an
     * automatic start until a stop or a start of a route picked by
     * hand. Written under lifecycleLock.
     */
    @Volatile private var autoMode: Boolean = false

    /**
     * True from the moment the service starts holding an unattended
     * reconnect (hold(): TUN kept closed, nothing connected, a retry on
     * a timer) until a start ends with a route up or everything
     * released, or a stop. A person's Connect then joins the hold
     * (StayOn.personJoinsHold).
     */
    @Volatile private var inHold: Boolean = false

    /** The service instance alive in this process, for [pokeFollow]. */
    @Volatile private var live: DaalVpnService? = null

    /** One follow at most is queued on the control thread. */
    private val followQueued = java.util.concurrent.atomic.AtomicBoolean(false)

    /** The last switch that did not take; see SwitchPolicy.SwitchNote. */
    @Volatile private var lastSwitch: SwitchPolicy.SwitchNote? = null

    /**
     * The one thread engine lifecycle calls are made on. Process-wide,
     * not per service instance: Android may destroy one instance and
     * create another between a stop and the next start, and the two
     * must still queue behind each other.
     */
    private val control: ExecutorService = Executors.newSingleThreadExecutor { r ->
      Thread(r, "daal-vpn-control").apply { isDaemon = true }
    }

    /**
     * The one thread the engine is told about the network on. Not
     * [control]: a connect blocked there for the length of a search
     * must not hold back "the phone has no network".
     */
    private val network: ExecutorService = Executors.newSingleThreadExecutor { r ->
      Thread(r, "daal-vpn-network").apply { isDaemon = true }
    }

    /** True while the service's network callback is registered. */
    @Volatile private var reportingNetwork: Boolean = false

    /** The facts the engine last accepted since the watch started. */
    @Volatile private var lastNetFacts: NetworkWatch.Facts? = null

    /**
     * The facts the engine last accepted from ANY host reporter in this
     * process (this service, or the field probe's watch). Unlike
     * [lastNetFacts] it is NOT cleared when the watch stops: after a
     * Disconnect the engine still files what it remembers under this
     * network, and vpn_status compares it with the network the phone is
     * on now (`network_same`). An engine re-initialised since (a panic
     * wipe, a restart in process) forgets its host facts, and the page
     * checks that itself (the `from_host` flag of the diagnostics).
     */
    @Volatile private var engineNetFacts: NetworkWatch.Facts? = null

    /** When a search was last started by the network coming back (elapsedRealtime). */
    @Volatile private var lastNetRetryAt: Long = 0L

    /** Guards generation/starting/connected transitions and the pump. */
    private val lifecycleLock = Any()

    /** Bumped by every start and every stop; the newest request wins. */
    private val generation = AtomicInteger(0)

    /**
     * The generation of the newest START request, and of the newest
     * start the control thread has FINISHED (succeeded, failed or
     * abandoned). Starts run in request order on one thread, so
     * `finishedStartGen < lastStartGen` is exactly "a start is queued
     * or running".
     */
    @Volatile private var lastStartGen: Int = 0
    @Volatile private var finishedStartGen: Int = 0

    /**
     * Serialises "this start is finished" and "this start is inside
     * setRoute" with a cancel thread's clearRoute call.
     */
    private val cancelLock = Any()

    /**
     * Stops asked for and their engine teardowns (StopWait,
     * PANIC-WIPE-CRASH): what vpnStop waits for before it answers.
     */
    private val stops = StopWait(now = { SystemClock.elapsedRealtime() }, sleep = { Thread.sleep(it) })

    /** Read BEFORE sending ACTION_STOP; handed to [awaitStopped]. */
    @JvmStatic fun stopTicket(): Int = stops.ticket()

    /**
     * Waits (on the caller's thread, never the main one) until a stop
     * asked after [ticket] has had its engine teardown and none is still
     * queued, or until [timeoutMs] has passed. True when it finished in
     * time.
     */
    @JvmStatic fun awaitStopped(ticket: Int, timeoutMs: Long): Boolean =
      stops.await(ticket, timeoutMs, STOP_POLL_MS)

    @JvmStatic fun isConnected(): Boolean = connected
    @JvmStatic fun currentRouteId(): String? = activeRouteId

    /**
     * The service exists (created and not yet destroyed): Daal itself is
     * connecting, connected or stopping. The network test's VPN watch
     * uses it to tell Daal's own tunnel from another app's.
     */
    @JvmStatic fun isRunning(): Boolean = live != null
    @JvmStatic fun lastSwitchNote(): SwitchPolicy.SwitchNote? = lastSwitch

    /** The engine's automatic connect is in charge of the connection. */
    @JvmStatic fun isAuto(): Boolean = autoMode

    /**
     * F17-D: whether Daal is the phone's Always-on VPN
     * (VpnService.isAlwaysOn, Android 10 and later). Null below that and
     * while the service is not running: only a running VpnService can
     * tell.
     */
    @JvmStatic fun alwaysOn(): Boolean? {
      val s = live ?: return null
      if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return null
      return try { s.isAlwaysOn } catch (_: Throwable) { null }
    }

    /**
     * Whether Always-on VPN blocks connections without it
     * (VpnService.isLockdownEnabled, Android 10 and later), for the field
     * test's power facts. Null below that and while the service is not
     * running.
     */
    @JvmStatic fun lockdown(): Boolean? {
      val s = live ?: return null
      if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return null
      return try { s.isLockdownEnabled } catch (_: Throwable) { null }
    }

    /**
     * The service is up and is itself telling the engine about the
     * phone's network. The page must then not send its own, poorer
     * fact (it knows neither the kind nor the identity).
     */
    @JvmStatic fun isReportingNetwork(): Boolean = reportingNetwork

    /** See [engineNetFacts]. Null before any reporter was heard. */
    @JvmStatic fun engineNetwork(): NetworkWatch.Facts? = engineNetFacts

    /** Another host reporter (FieldProbeWatch) had [f] accepted by the engine. */
    @JvmStatic fun noteEngineNetwork(f: NetworkWatch.Facts) {
      engineNetFacts = f
    }

    /**
     * The TUN is held with no route behind it while an automatic
     * connect is in charge (see [SwitchPolicy.holding]): every other
     * app is cut off until a route is up or the person disconnects.
     */
    @JvmStatic fun isHolding(): Boolean = SwitchPolicy.holding(autoMode, tunUp, connected)

    /**
     * Any thread; returns at once. Called when the page asks for
     * vpnStatus: if the engine may have moved to another route by
     * itself, look now rather than at the next timer turn. The answer
     * the page gets is the one already known; the next one is current.
     */
    @JvmStatic fun pokeFollow() { live?.queueFollow() }
  }
}
