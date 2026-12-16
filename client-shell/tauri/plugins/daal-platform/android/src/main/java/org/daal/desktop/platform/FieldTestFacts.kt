package org.daal.desktop.platform

import android.app.ActivityManager
import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.Build
import android.os.PowerManager
import android.os.SystemClock
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import java.net.Inet6Address
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import org.json.JSONArray
import org.json.JSONObject
import org.daal.desktop.vpn.DaalVpnService
import org.daal.desktop.vpn.LastExit
import org.daal.desktop.vpn.NetResend
import org.daal.desktop.vpn.StartResend
import org.daal.desktop.vpn.StartSequence
import org.daal.desktop.vpn.StayOnStore

/**
 * Field test host events (specs/field-test-v1.md §11.3): what only the
 * phone knows about itself, for the engine's test-mode record — why the
 * last process ended, what the VPN service did and why, what the
 * watchdog decided, the power state, and the network under the tunnel
 * (operator names, MCC-MNC, DNS servers, Private DNS, validated /
 * metered / roaming / captive / IPv6).
 *
 * TEST PHONES ONLY. The engine records an event only while test mode is
 * on for this phone (a field-test engine AND a signed per-tester switch);
 * a release engine answers `{"compiled":false}`, and from then on this
 * object does nothing at all for the rest of the process. Events:
 *
 *  - `process_start`: whenever the engine is a field-test build, on or
 *    off, once per process (the plugin's load, or the VPN service's
 *    engine start in a process no activity ran in); and again, marked
 *    `resent` (device facts only), each time test mode comes on after
 *    that, with a `power` record (StartResend);
 *  - `vpn` (the service's, and the plugin's VPN permission step),
 *    `watchdog`, `power`, `net`: only while test mode is on (the
 *    engine's answer, cached for [STATUS_TTL_MS], asked again at every
 *    VPN start and every [STATUS_TTL_MS] while a field-test engine runs).
 *    `net` is sent again (for the network the VPN service watches) when
 *    test mode comes on and at every engine start: the engine's session
 *    may be new and hold no phone facts (NetResend).
 *
 * Every field is a closed word, a bounded number or a bounded label
 * (the native side checks the shape again before the engine sees it).
 * No relay, route or key is in any of them, and none of them is logged:
 * nothing here writes to logcat.
 *
 * ISOLATION. Every entry point returns at once, from any thread, and
 * never throws: the work runs on one low-priority thread of its own.
 * Nothing here can delay or fail connecting or the VPN.
 */
object FieldTestFacts {

  /** How long the engine's "test mode on" answer is trusted. */
  private const val STATUS_TTL_MS = 10 * 60 * 1000L

  /** Events held while the engine is not up yet, and for how long. */
  private const val PENDING_MAX = 16
  private const val PENDING_MAX_AGE_MS = 10 * 60 * 1000L

  /** When to ask again while the engine is not up (then give up). */
  private val RETRY_MS = longArrayOf(2_000, 5_000, 15_000, 30_000, 60_000, 120_000, 300_000)

  /** Android reports a network in pieces; the last piece wins. */
  private const val NET_SETTLE_MS = 2_000L

  /** True once the engine said it is not a field-test build: do nothing. */
  @Volatile private var notCompiled = false

  private val worker: ScheduledExecutorService by lazy {
    Executors.newSingleThreadScheduledExecutor { r ->
      Thread(r, "daal-fieldtest").apply {
        isDaemon = true
        priority = Thread.MIN_PRIORITY
      }
    }
  }

  // ---- worker-thread state -------------------------------------------

  private class Status(val compiled: Boolean, val on: Boolean)
  private class Pending(val at: Long, val json: String)

  private var app: Context? = null
  private var status: Status? = null
  private var statusAt = 0L
  private val starts = StartResend()
  private val pending = ArrayDeque<Pending>()
  private var retryIdx = 0
  private var retry: ScheduledFuture<*>? = null
  private var netTask: ScheduledFuture<*>? = null
  private val netSent = NetResend()
  /** The network the VPN service's callback last named (null: lost, not watching, or none yet). */
  private var watched: Network? = null
  /** Asks the status again every STATUS_TTL_MS while a field-test engine runs. */
  private var poll: ScheduledFuture<*>? = null

  // ---- entry points (any thread, return at once, never throw) --------

  /**
   * The process started, or the engine has just been started in it
   * (DaalCoreBridge.ensureEngine answered 0). The first call builds the
   * `process_start` event; every call asks the engine's status afresh.
   */
  fun processStart(ctx: Context) = post(ctx) { c ->
    if (!starts.built) {
      val body = processStartJson(c)
      starts.built(body, try { JSONObject(body).put("resent", true).toString() } catch (_: Throwable) { null })
    }
    status(force = true)
    settle(c)
    // Every engine start (the process's, or ensureEngine's at a VPN
    // start): its session may be new and hold no phone facts. A repeat
    // of the facts it has is dropped there.
    resendNet(c)
  }

  /**
   * The VPN service: [what] is start | established | stop | revoke |
   * establish_failed; [why] a code word of the service's own (never a
   * route or an address); [origin] is asked on the worker (it may ask
   * Android whether Daal is the Always-on VPN).
   */
  fun vpn(ctx: Context, what: String, gen: Int, why: String, attempt: Int, origin: () -> String) = post(ctx) { c ->
    val json = JSONObject().apply {
      put("kind", "vpn")
      put("what", what)
      put("gen", gen.coerceAtLeast(0))
      put("origin", origin())
      put("why", word(why))
      put("retry", attempt.coerceAtLeast(0))
    }.toString()
    // A VPN start is when the answer is asked again (§11.3).
    val start = what == "start"
    send(c, json, force = start)
    if (start && status?.let { it.compiled && it.on } == true) deliver(powerJson(c))
  }

  /**
   * The plugin's VPN permission step (DaalPlatformPlugin.vpnStart): [what]
   * is consent_asked | consent_blocked | consent_denied | start_failed;
   * [why] a code word (ConsentVerdict's, or the exception's class name,
   * never its message); [elapsedMs] from asking to the answer (null:
   * none); [otherVpn] whether another app's VPN is up (null: not known).
   * No other app's name or address. The person asked to connect, so
   * origin is `user`; the service's own `start` follows a granted one.
   */
  fun consent(ctx: Context, what: String, why: String, elapsedMs: Long?, otherVpn: Boolean?) = post(ctx) { c ->
    val json = JSONObject().apply {
      put("kind", "vpn")
      put("what", what)
      put("gen", 0)
      put("origin", "user")
      put("why", word(why))
      put("retry", 0)
      if (elapsedMs != null && elapsedMs >= 0) put("elapsed_ms", elapsedMs.coerceAtMost(Int.MAX_VALUE.toLong()))
      if (otherVpn != null) put("other_vpn", otherVpn)
    }.toString()
    // Asking is a VPN start as far as the status goes (§11.3).
    send(c, json, force = what == "consent_asked")
  }

  /**
   * The VPN service no longer watches the network (it stopped): what its
   * callback last named is no longer known to be the network in use, and
   * a settle still due for it is dropped.
   */
  fun unwatched(ctx: Context) = post(ctx) { _ ->
    watched = null
    netTask?.cancel(false)
    netTask = null
  }

  /** StayOnJob: [decision] restart | skip | ok, [why] a code word. */
  fun watchdog(ctx: Context, decision: String, why: String) = post(ctx) { c ->
    val json = JSONObject().apply {
      put("kind", "watchdog")
      put("decision", decision)
      put("why", word(why))
    }.toString()
    send(c, json, force = false)
  }

  /**
   * The VPN service's network callback: [network] (not a VPN, has
   * internet) changed its capabilities or link, or null when it was
   * lost. Settles for [NET_SETTLE_MS]; the same facts are sent once.
   */
  fun net(ctx: Context, network: Network?) = post(ctx) { c ->
    watched = network
    netTask?.cancel(false)
    netTask = try {
      worker.schedule({ guarded { sendNet(c, network) } }, NET_SETTLE_MS, TimeUnit.MILLISECONDS)
    } catch (_: Throwable) {
      null
    }
  }

  /** The word for who started the VPN (§11.3 `origin`). Worker thread. */
  fun originOf(origin: StartSequence.Origin, reconnect: Boolean): String = when {
    reconnect -> "reconnect"
    origin == StartSequence.Origin.PERSON -> "user"
    origin == StartSequence.Origin.RESTORE -> "stay_on"
    DaalVpnService.alwaysOn() == true -> "always_on"
    else -> "other"
  }

  // ---- the worker ------------------------------------------------------

  private fun post(ctx: Context, block: (Context) -> Unit) {
    if (notCompiled) return
    try {
      val c = ctx.applicationContext ?: ctx
      worker.execute {
        guarded {
          if (app == null) app = c
          block(app ?: c)
        }
      }
    } catch (_: Throwable) {
      // A rejected task (or anything else): test mode loses one event.
    }
  }

  private inline fun guarded(block: () -> Unit) {
    try {
      block()
    } catch (_: Throwable) {
      // Never past this point: test mode must not touch the app.
    }
  }

  /**
   * The engine's answer, from the cache unless [force] or it is stale.
   * Null while the engine is not up. An app library without the call,
   * or an answer that cannot be read, counts as "not compiled".
   */
  private fun status(force: Boolean): Status? {
    val now = SystemClock.elapsedRealtime()
    status?.let { s ->
      if (!s.compiled) return s
      if (!force && now - statusAt < STATUS_TTL_MS) return s
    }
    val body = try {
      DaalCoreBridge.fieldTestStatus()
    } catch (_: UnsatisfiedLinkError) {
      "{}"
    } catch (_: Throwable) {
      null
    } ?: return null
    val s = try {
      val o = JSONObject(body)
      Status(o.optBoolean("compiled", false), o.optBoolean("on", false))
    } catch (_: Throwable) {
      Status(compiled = false, on = false)
    }
    status = s
    statusAt = now
    if (!s.compiled) {
      stand()
      return s
    }
    if (netSent.status(s.on)) {
      // Test mode came on in a running process: the new session has no
      // phone facts. Decided now (before a first process_start send that
      // may follow in this same task, which covers it); sent not from
      // here (a send asks the status itself).
      val again = starts.turnedOn()
      try {
        worker.execute {
          guarded {
            app?.let { c ->
              if (again != null) {
                deliver(again)
                deliver(powerJson(c))
              }
              sendNet(c, watched)
            }
          }
        }
      } catch (_: Throwable) {}
    }
    if (poll == null) {
      // Test mode can come on with no VPN event and no network change
      // (a file import while connected): ask again now and then.
      poll = try {
        worker.scheduleWithFixedDelay({ guarded { status(force = true) } }, STATUS_TTL_MS, STATUS_TTL_MS, TimeUnit.MILLISECONDS)
      } catch (_: Throwable) {
        null
      }
    }
    return s
  }

  /** Not a field-test engine: drop everything and stop for good. */
  private fun stand() {
    notCompiled = true
    pending.clear()
    starts.clear()
    retry?.cancel(false)
    netTask?.cancel(false)
    poll?.cancel(false)
    try {
      worker.shutdown()
    } catch (_: Throwable) {}
  }

  /**
   * Send [json] when test mode is on; hold it while the engine is not
   * up; drop it when off.
   */
  private fun send(c: Context, json: String?, force: Boolean) {
    if (json == null) return
    val s = status(force)
    if (s == null) {
      hold(json)
      return
    }
    settle(c)
    if (s.compiled && s.on) deliver(json)
  }

  private fun hold(json: String) {
    while (pending.size >= PENDING_MAX) pending.removeFirstOrNull()
    pending.addLast(Pending(SystemClock.elapsedRealtime(), json))
    scheduleRetry()
  }

  /**
   * The status is known (or still not): send `process_start` once if
   * this is a field-test engine, then what was held if test mode is on.
   */
  private fun settle(c: Context) {
    val s = status(force = false)
    if (s == null) {
      if (starts.due() != null || pending.isNotEmpty()) scheduleRetry()
      return
    }
    retry?.cancel(false)
    retry = null
    retryIdx = 0
    if (!s.compiled) return
    val ps = starts.due()
    if (ps != null) {
      val rc = deliver(ps)
      starts.answered(rc)
      // 1 (ignored, test mode off): kept, and sent again when it comes on.
      if (rc >= 0) {
        if (s.on) {
          deliver(powerJson(c))
          sendNet(c, watched, settled = false)
        }
      }
    }
    val now = SystemClock.elapsedRealtime()
    while (true) {
      val p = pending.removeFirstOrNull() ?: break
      if (s.on && now - p.at <= PENDING_MAX_AGE_MS) deliver(p.json)
    }
  }

  private fun scheduleRetry() {
    if (retry != null) return
    if (retryIdx >= RETRY_MS.size) {
      pending.clear()
      return
    }
    val delay = RETRY_MS[retryIdx++]
    retry = try {
      worker.schedule({
        guarded {
          retry = null
          app?.let { settle(it) }
        }
      }, delay, TimeUnit.MILLISECONDS)
    } catch (_: Throwable) {
      null
    }
  }

  /** One engine call: 0 recorded, 1 ignored, -1 refused or not up. */
  private fun deliver(json: String?): Int {
    if (json == null) return -1
    return try {
      DaalCoreBridge.fieldTestEvent(json)
    } catch (_: Throwable) {
      -1
    }
  }

  /**
   * [network] as it is now (or, when null or gone, the default network
   * when it is not a VPN, else the best network that has internet and is
   * not a VPN: NetResend.pick; "none" when there is no such).
   * [settled]: called by the settle timer (status asked as usual).
   */
  private fun sendNet(c: Context, network: Network?, settled: Boolean = true) {
    val s = if (settled) status(force = false) else status
    if (s == null || !s.compiled || !s.on) return
    val json = netJson(c, network) ?: return
    if (!netSent.wanted(json)) return
    netSent.answered(json, deliver(json))
  }

  /** The facts of the watched network (or the best one), even if sent before. */
  private fun resendNet(c: Context) {
    netSent.forget()
    sendNet(c, watched)
  }

  // ---- the events --------------------------------------------------------

  private fun processStartJson(c: Context): String {
    val am = c.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
    val exit = JSONObject().put("reason", "unknown")
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && am != null) {
      try {
        // The app's own process only: WebView's sandboxed renderer dies
        // just after it and would be the newest record (LastExit).
        val records = am.getHistoricalProcessExitReasons(c.packageName, 0, LastExit.ASK).map {
          LastExit.Record(it.processName, it.reason, it.status, it.timestamp)
        }
        val e = LastExit.of(records, c.packageName)
        if (e != null) {
          exit.put("reason", LastExit.word(e.reason))
          exit.put("status", e.status)
          exit.put("at", time(e.timestamp))
        }
      } catch (_: Throwable) {}
    }
    return JSONObject().apply {
      put("kind", "process_start")
      put("exit", exit)
      put("vpn_wanted", try { StayOnStore.wanted(c) } catch (_: Throwable) { false })
      put("vpn_running", DaalVpnService.isRunning())
      put("sdk", Build.VERSION.SDK_INT)
      put("release", (Build.VERSION.RELEASE ?: "").filter { it in '0'..'9' || it == '.' }.take(8))
      put("maker", label(Build.MANUFACTURER, 24))
      put("model", label(Build.MODEL, 40))
      put("low_ram", try { am?.isLowRamDevice ?: JSONObject.NULL } catch (_: Throwable) { JSONObject.NULL })
    }.toString()
  }

  private fun powerJson(c: Context): String? = try {
    val pm = c.getSystemService(Context.POWER_SERVICE) as? PowerManager
    val cm = c.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
    val bm = c.getSystemService(Context.BATTERY_SERVICE) as? BatteryManager
    val pct = try { bm?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY) } catch (_: Throwable) { null }
    JSONObject().apply {
      put("kind", "power")
      put("power_save", pm?.isPowerSaveMode == true)
      put("idle", pm?.isDeviceIdleMode == true)
      put("battery_exempt", try { pm?.isIgnoringBatteryOptimizations(c.packageName) == true } catch (_: Throwable) { false })
      put(
        "data_saver",
        when (try { cm?.restrictBackgroundStatus } catch (_: Throwable) { null }) {
          ConnectivityManager.RESTRICT_BACKGROUND_STATUS_ENABLED -> "enabled"
          ConnectivityManager.RESTRICT_BACKGROUND_STATUS_WHITELISTED -> "whitelisted"
          else -> "disabled"
        },
      )
      put("always_on", DaalVpnService.alwaysOn() ?: JSONObject.NULL)
      put("lockdown", DaalVpnService.lockdown() ?: JSONObject.NULL)
      put("charging", try { bm?.isCharging ?: JSONObject.NULL } catch (_: Throwable) { JSONObject.NULL })
      put("battery_pct", if (pct != null && pct in 0..100) pct else JSONObject.NULL)
    }.toString()
  } catch (_: Throwable) {
    null
  }

  @Suppress("DEPRECATION")
  private fun netJson(c: Context, given: Network?): String? {
    val cm = c.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return null
    fun usable(n: Network): NetworkCapabilities? = try {
      cm.getNetworkCapabilities(n)?.takeIf {
        it.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
          !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
      }
    } catch (_: Throwable) {
      null
    }
    val seen = HashMap<Network, NetworkCapabilities?>()
    fun capsOf(n: Network) = seen.getOrPut(n) { usable(n) }
    val active = try { cm.activeNetwork } catch (_: Throwable) { null }
    val network = NetResend.pick(
      given,
      active,
      if (given != null && capsOf(given) != null) emptyList() else try { cm.allNetworks.toList() } catch (_: Throwable) { emptyList() },
      { capsOf(it) != null },
      { capsOf(it)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true },
    )
    val caps = network?.let { capsOf(it) }
    val link = network?.let { try { cm.getLinkProperties(it) } catch (_: Throwable) { null } }
    val o = JSONObject().put("kind", "net")
    if (caps == null) {
      o.put("type", "none")
    } else {
      val type = when {
        caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
        caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
        caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
        // Bluetooth, USB and the like have no word: not reported.
        else -> return null
      }
      o.put("type", type)
      o.put("validated", caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED))
      o.put("metered", !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED))
      o.put(
        "roaming",
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
          !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_ROAMING)
        } else {
          JSONObject.NULL
        },
      )
      o.put("captive", caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_CAPTIVE_PORTAL))
    }
    if (!o.has("validated")) {
      for (k in listOf("validated", "metered", "roaming", "captive")) o.put(k, JSONObject.NULL)
    }
    o.put("ipv6", if (link != null) globalIpv6(link) else JSONObject.NULL)
    // Another app's VPN up beside (or instead of) Daal's: yes / no only.
    OtherVpn.up(c)?.let { o.put("other_vpn", it) }
    val tm = telephony(c)
    o.put("sim_mccmnc", (try { tm?.simOperator } catch (_: Throwable) { null }).orEmpty().takeIf { mccMnc(it) } ?: "")
    o.put("sim_operator", label(try { tm?.simOperatorName } catch (_: Throwable) { null }, 32))
    o.put("net_operator", label(try { tm?.networkOperatorName } catch (_: Throwable) { null }, 32))
    val dns = JSONArray()
    if (link != null) {
      try {
        for (a in link.dnsServers) {
          if (dns.length() >= 4) break
          val s = a.hostAddress?.substringBefore('%').orEmpty()
          if (s.isNotEmpty()) dns.put(s)
        }
      } catch (_: Throwable) {}
    }
    o.put("dns", dns)
    if (link != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
      try {
        val name = link.privateDnsServerName.orEmpty()
        o.put(
          "private_dns",
          when {
            name.isNotEmpty() -> "strict"
            link.isPrivateDnsActive -> "opportunistic"
            else -> "off"
          },
        )
        o.put("private_dns_name", if (hostname(name)) name else "")
      } catch (_: Throwable) {}
    }
    return o.toString()
  }

  private fun globalIpv6(link: LinkProperties): Boolean = try {
    link.linkAddresses.any { la ->
      val a = la.address
      a is Inet6Address && !a.isLinkLocalAddress && !a.isSiteLocalAddress &&
        !a.isLoopbackAddress && !a.isAnyLocalAddress && (a.address[0].toInt() and 0xfe) != 0xfc
    }
  } catch (_: Throwable) {
    false
  }

  /** The SIM that carries mobile data. Needs no permission. */
  private fun telephony(c: Context): TelephonyManager? = try {
    var tm = c.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
    val sub = SubscriptionManager.getDefaultDataSubscriptionId()
    if (tm != null && sub != SubscriptionManager.INVALID_SUBSCRIPTION_ID) tm = tm.createForSubscriptionId(sub)
    tm
  } catch (_: Throwable) {
    null
  }

  // ---- shapes (as the engine and the native side check them) ----------

  private val HOSTNAME = Regex("^([A-Za-z0-9-]{1,63}\\.)+[A-Za-z]{2,24}$")

  private fun hostname(s: String): Boolean = s.length <= 64 && HOSTNAME.matches(s)

  private fun mccMnc(s: String): Boolean = s.length in 5..6 && s.all { it in '0'..'9' }

  /**
   * The capture rule for labels (§3.5): every character outside
   * [A-Za-z0-9 _+-] becomes a space, runs collapse, the ends are
   * trimmed, then the cap applies.
   */
  fun label(s: String?, max: Int): String {
    val b = StringBuilder()
    var space = false
    for (ch in s.orEmpty()) {
      val ok = ch in 'A'..'Z' || ch in 'a'..'z' || ch in '0'..'9' || ch == '_' || ch == '+' || ch == '-'
      if (!ok) {
        if (!space && b.isNotEmpty()) b.append(' ')
        space = true
        continue
      }
      space = false
      b.append(ch)
    }
    var out = b.toString().trimEnd()
    if (out.length > max) out = out.substring(0, max).trimEnd()
    return out
  }

  /** A code word: [a-z0-9_], at most 32. */
  fun word(s: String): String {
    val b = StringBuilder()
    for (ch in s.lowercase(Locale.ROOT)) {
      if (b.length >= 32) break
      b.append(if (ch in 'a'..'z' || ch in '0'..'9') ch else '_')
    }
    return b.toString()
  }

  /** The bundle's time: UTC, milliseconds. */
  private fun time(ms: Long): String =
    SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss.SSS'Z'", Locale.US).apply {
      timeZone = TimeZone.getTimeZone("UTC")
    }.format(Date(ms))
}
