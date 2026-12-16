package org.daal.desktop.platform

import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.net.VpnService
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.graphics.Color
import android.os.PersistableBundle
import android.view.View
import android.view.WindowManager
import android.webkit.WebView
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.activity.result.ActivityResult
import app.tauri.Logger
import app.tauri.annotation.ActivityCallback
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.util.concurrent.TimeUnit
import org.daal.desktop.vpn.BACK_JS
import org.daal.desktop.vpn.ConsentVerdict
import org.daal.desktop.vpn.StayOn
import org.daal.desktop.vpn.StayOnStore
import org.daal.desktop.vpn.DaalVpnService
import org.daal.desktop.vpn.LinkResolvers
import org.daal.desktop.vpn.NetworkNow
import org.daal.desktop.vpn.NetworkWatch
import org.daal.desktop.vpn.SecureFlagChange
import org.daal.desktop.vpn.SecureScreen
import org.daal.desktop.vpn.backWasHandled

@InvokeArg
class VpnStartArgs {
  /**
   * The route to connect. ABSENT OR EMPTY = connect automatically: the
   * service asks the engine to pick a route, try it and move on.
   */
  var routeId: String? = null
}

@InvokeArg
class FieldProbeWatchArgs {
  /** true when a network test is starting; false when it has ended. */
  var on: Boolean = false
}

@InvokeArg
class SecureScreenArgs {
  /** true while a screen showing the recovery words is mounted. */
  var on: Boolean = false
}

@InvokeArg
class ClipboardWriteArgs {
  /** What a Copy button copies. May be a key: never logged. */
  var text: String = ""
}

/**
 * Tauri Mobile plugin entry point on Android. Mirrors the Rust
 * `commands::vpn_*` surface declared in src/commands.rs.
 *
 *   vpnStart(routeId): prepares VpnService (system consent dialog
 *       if needed) and starts DaalVpnService with the chosen route —
 *       or, with no routeId, lets the engine choose (automatic
 *       connect). The consent flow is the same either way.
 *   vpnStop():          stops DaalVpnService (engine_clear_tun_fd), and
 *                       with it the wish to stay connected (F17).
 *   openVpnSettings() / openBatterySettings(): F17-D, Always-on VPN and
 *                       the battery exemption.
 *   vpnStatus():        thin status read; the engine itself does
 *                       not currently expose a "connected" boolean,
 *                       so we mirror the in-Kotlin lifecycle flag
 *                       on DaalCoreBridge.
 *
 * One instance per activity: Tauri loads it into the first activity, and
 * MainActivity.reloadPlugins into every later one (wave 10: the process
 * outlives its activity, see the onDestroy below).
 *
 * The plugin does NOT itself touch libdaalcore.so — that goes through
 * DaalCoreBridge, which is the only JNI surface in this module so the
 * native-symbol contract stays explicit.
 */
@TauriPlugin
class DaalPlatformPlugin(private val activity: Activity) : Plugin(activity) {

  /**
   * The system Back, answered by the app itself.
   *
   * The UI keeps one back stack in JS (client-ui/src/lib/backStack.ts)
   * and publishes `window.__daalBack()`: it runs the topmost handler
   * (close a sheet, go back one page) and returns true, or returns
   * false when nothing is open. Going through the web view's history
   * instead does not hold: Chromium skips a history entry the page
   * added without a touch, so the second Back in a row left the app
   * (seen on the phone 2026-11-19).
   *
   * This callback is added after the web view's own, so it is asked
   * first. When the page has nothing to close (or does not answer),
   * it steps aside and Back goes on to the default: leave the app.
   */
  override fun load(webView: WebView) {
    super.load(webView)
    keepClearOfSystemBars(webView)
    // The page scrolls inside its own areas; the WebView's own bar only
    // showed as a stray line at the screen's edge.
    webView.isVerticalScrollBarEnabled = false
    webView.isHorizontalScrollBarEnabled = false
    webView.overScrollMode = View.OVER_SCROLL_NEVER
    DownloadsSaver.context = activity.applicationContext
    // Android 7-9: a save asks for storage with the system's dialog,
    // which needs the activity.
    DownloadsSaver.setActivity(activity)
    ShareText.context = activity.applicationContext
    ShareText.setActivity(activity)
    // "Open with Daal" / "Share to Daal": the file or text Daal was
    // started with is held for the page, which takes it with
    // `take_opened_file` once it is up. No event here: the page is not
    // listening yet.
    OpenedFiles.context = activity.applicationContext
    OpenedFiles.offer(activity, activity.intent)
    // The phone's DNS servers to the engine from app scope, connected
    // or not: the update ladder's DNS reader needs them, and the check
    // of the backup update routes runs with no VPN service.
    LinkResolvers.startAppScope(activity.applicationContext)
    // Field test (specs/field-test-v1.md §11.3): why the last process
    // ended, and the power state, for a test phone's record. Returns at
    // once; does nothing at all with a release engine.
    FieldTestFacts.processStart(activity.applicationContext)
    // A page that loads has asked for nothing yet (PB-20).
    applySecureFlag(synchronized(secure) { secure.atLoad() })
    val host = activity as? ComponentActivity ?: return
    val callback = object : OnBackPressedCallback(true) {
      override fun handleOnBackPressed() {
        val self = this
        try {
          webView.evaluateJavascript(BACK_JS) { result ->
            if (!backWasHandled(result)) {
              self.isEnabled = false
              try {
                host.onBackPressedDispatcher.onBackPressed()
              } finally {
                self.isEnabled = true
              }
            }
          }
        } catch (t: Throwable) {
          Logger.error("DaalPlatformPlugin back failed: ${t.message}")
          self.isEnabled = false
          try {
            host.onBackPressedDispatcher.onBackPressed()
          } finally {
            self.isEnabled = true
          }
        }
      }
    }
    host.onBackPressedDispatcher.addCallback(host, callback)
  }

  /** A list the engine did not take yet (its library was not loaded) goes again. */
  override fun onResume() {
    super.onResume()
    LinkResolvers.retryPending()
  }

  /**
   * Stop listening; the engine keeps the list it holds. The activity
   * going away no longer ends the process (wave 10: the shell prevents
   * the exit, and the VPN service and engine stay); while the person
   * wants to be connected a one-off check a few seconds later is the
   * safety net in case it dies anyway.
   */
  override fun onDestroy() {
    val ctx = activity.applicationContext
    LinkResolvers.stopAppScope(ctx)
    if (StayOn.soonCheckAfterUiGone(StayOnStore.wanted(ctx))) StayOnStore.scheduleSoon(ctx)
    super.onDestroy()
  }

  /**
   * A file opened with Daal, or a file or text shared to it, while Daal
   * runs (the activity is singleTask, so it comes here rather than
   * starting a second Daal). Held, and Rust is told: it stages the file
   * and fires `daal://opened-file` once the page has asked for files
   * (src-tauri/src/opened.rs). Nothing is imported.
   */
  override fun onNewIntent(intent: Intent) {
    super.onNewIntent(intent)
    if (OpenedFiles.offer(activity, intent)) OpenedFiles.notifyArrived()
  }

  /**
   * Keep the page between the system bars.
   *
   * The activity draws edge to edge and the page relied on the web
   * view reporting the bars as CSS safe-area insets. Older web views
   * report none: on an Xperia with Android 12 and three-button
   * navigation the tab bar sat underneath the system buttons (seen
   * 2026-11-19). The bars (and the keyboard) are instead taken off the
   * web view's parent as padding, here, on every device, and the insets
   * are consumed so a newer web view does not add them a second time.
   */
  private fun keepClearOfSystemBars(webView: WebView) {
    val host = (webView.parent as? View) ?: webView
    host.setBackgroundColor(PAGE_BACKGROUND)
    ViewCompat.setOnApplyWindowInsetsListener(host) { v, insets ->
      val bars = insets.getInsets(
        WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
      )
      val ime = insets.getInsets(WindowInsetsCompat.Type.ime())
      v.setPadding(bars.left, bars.top, bars.right, maxOf(bars.bottom, ime.bottom))
      WindowInsetsCompat.CONSUMED
    }
    ViewCompat.requestApplyInsets(host)
  }

  private val secure = SecureScreen()

  /** On the UI thread only. */
  private fun setSecureFlag(change: SecureFlagChange) {
    when (change) {
      SecureFlagChange.ADD -> activity.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
      SecureFlagChange.CLEAR -> activity.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
      SecureFlagChange.NONE -> {}
    }
  }

  private fun applySecureFlag(change: SecureFlagChange) {
    activity.runOnUiThread { setSecureFlag(change) }
  }

  /**
   * PB-20: keep the recovery words out of screenshots, screen recording
   * and the recent-apps thumbnail. The page sets it while the words
   * screen, the type-back screen or the restore words entry is mounted
   * and clears it when none is (`platform_secure_screen` in src-tauri).
   */
  @Command
  fun secureScreen(invoke: Invoke) {
    try {
      val args = invoke.parseArgs(SecureScreenArgs::class.java)
      // Decide and apply in the same UI-thread task: the window then
      // gets the changes in the order they were decided. (The page also
      // sends one call at a time; see useSecureScreen.ts.)
      activity.runOnUiThread {
        try {
          setSecureFlag(synchronized(secure) { secure.request(args.on) })
          invoke.resolve(JSObject().apply { put("on", args.on) })
        } catch (t: Throwable) {
          Logger.error("DaalPlatformPlugin.secureScreen failed: ${t.message}")
          invoke.reject(t.message ?: "secureScreen failed")
        }
      }
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.secureScreen failed: ${t.message}")
      invoke.reject(t.message ?: "secureScreen failed")
    }
  }

  /**
   * Paste: the text on the clipboard, "" when there is none or it is not
   * text. The page's own navigator.clipboard.readText() is refused by the
   * Android web view, so every Paste button comes here
   * (`platform_clipboard_read` in src-tauri, client-ui/src/lib/clipboard.ts).
   * Android lets the app in focus read the clipboard, which it is when a
   * Paste button is pressed. The text may be a key: it is handed back
   * and never logged.
   */
  @Command
  fun clipboardRead(invoke: Invoke) {
    activity.runOnUiThread {
      try {
        val cm = activity.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        val clip = cm?.primaryClip
        val text = if (clip != null && clip.itemCount > 0) {
          clip.getItemAt(0).coerceToText(activity)?.toString() ?: ""
        } else {
          ""
        }
        invoke.resolve(JSObject().apply { put("text", text) })
      } catch (t: Throwable) {
        Logger.error("DaalPlatformPlugin.clipboardRead failed: ${t.javaClass.simpleName}")
        invoke.reject("clipboardRead failed")
      }
    }
  }

  /**
   * Copy: put `text` on the clipboard (`platform_clipboard_write` in
   * src-tauri). The web view's navigator.clipboard.writeText() needs a
   * fresh tap, which a Copy that first waits for the app (a file, a
   * script, a report) no longer has. Marked sensitive, so Android 13 and
   * later do not show it in the "copied" preview: it may be a key.
   * Never logged.
   */
  @Command
  fun clipboardWrite(invoke: Invoke) {
    try {
      val args = invoke.parseArgs(ClipboardWriteArgs::class.java)
      activity.runOnUiThread {
        try {
          val cm = activity.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
          val clip = ClipData.newPlainText("Daal", args.text)
          // ClipDescription.EXTRA_IS_SENSITIVE (API 33), by its value so
          // older systems simply ignore it.
          clip.description.extras = PersistableBundle().apply {
            putBoolean("android.content.extra.IS_SENSITIVE", true)
          }
          cm.setPrimaryClip(clip)
          invoke.resolve(JSObject().apply { put("written", true) })
        } catch (t: Throwable) {
          Logger.error("DaalPlatformPlugin.clipboardWrite failed: ${t.javaClass.simpleName}")
          invoke.reject("clipboardWrite failed")
        }
      }
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.clipboardWrite failed: ${t.javaClass.simpleName}")
      invoke.reject("clipboardWrite failed")
    }
  }

  /**
   * The network test (specs/field-probe-v2.md). Reached from the app's
   * own field_probe_* commands in src-tauri, not from the page.
   *
   * on = true: answer what the engine's start needs from the phone (the
   * network's DNS servers, Private DNS mode, VPN up, global IPv6,
   * "blocked without VPN") and start watching for the length of the
   * run: network facts to the engine, a cancel the moment a VPN
   * appears or Daal's activity stops, and the screen kept on
   * (FieldProbeWatch). on = false: stop watching; answers the same
   * facts, read again.
   *
   * The DNS server addresses travel to Rust and on into the engine's
   * memory; neither side logs them.
   */
  @Command
  fun fieldProbeWatch(invoke: Invoke) {
    try {
      val args = invoke.parseArgs(FieldProbeWatchArgs::class.java)
      val ctx = activity.applicationContext
      val first = if (args.on) {
        FieldProbeWatch.start(activity)
      } else {
        FieldProbeWatch.stop()
        null
      }
      val f = FieldProbeWatch.hostFacts(ctx)
      val dns = app.tauri.plugin.JSArray()
      for (d in f.dnsServers) dns.put(d)
      val reply = JSObject().apply {
        put("watching", args.on)
        put("dns_servers", dns)
        put("private_dns", f.privateDns)
        put("vpn_active", f.vpnActive)
        put("ipv6_global", f.ipv6Global)
        put("blocked", f.blocked)
      }
      if (first == null) {
        invoke.resolve(reply)
      } else {
        // The engine's network test reads the network's kind, flags and
        // id once, at its start: answer when the first facts are there
        // (bounded), as DaalVpnService does before a search. A network
        // Android could not describe at once is reported by the watch
        // within DESCRIBE_WAIT_MS, hence the longer bound; usually the
        // facts are in within milliseconds. The wait is on a thread of
        // its own.
        Thread({
          try {
            if (!first.await(NetworkWatch.SEARCH_FACTS_WAIT_MS, TimeUnit.MILLISECONDS)) {
              Logger.warn("DaalPlatformPlugin.fieldProbeWatch: the first network facts are not in the engine yet")
            }
          } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
          }
          invoke.resolve(reply)
        }, "daal-fieldprobe-first-facts").start()
      }
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.fieldProbeWatch failed: ${t.javaClass.simpleName}")
      invoke.reject(t.message ?: "fieldProbeWatch failed")
    }
  }

  private var pendingStartArgs: VpnStartArgs? = null
  private var pendingInvoke: Invoke? = null
  /** When Android's VPN permission screen was asked for (elapsedRealtime). */
  private var consentAskedAt = 0L

  /**
   * Rejects with a closed code the page reads (client-ui/src/lib/
   * vpnConsent.ts), never Android's or Kotlin's own words, when the
   * VPN permission step fails: ConsentVerdict.CODE_BLOCKED (another VPN
   * app keeps Daal from it: field finding 2026-12-15, Psiphon as the
   * Always-on VPN) or CODE_DENIED. Each step is also a field-test `vpn`
   * event (consent_asked / consent_blocked / consent_denied /
   * start_failed) on a test phone.
   */
  @Command
  fun vpnStart(invoke: Invoke) {
    try {
      val args = invoke.parseArgs(VpnStartArgs::class.java)
      val consent = VpnService.prepare(activity)
      if (consent != null) {
        // User has not yet granted VPN consent. Capture the invoke
        // and route through ActivityCallback so we can resume once
        // the system Activity returns.
        pendingStartArgs = args
        pendingInvoke = invoke
        FieldTestFacts.consent(activity, "consent_asked", "prepare", null, OtherVpn.up(activity))
        consentAskedAt = SystemClock.elapsedRealtime()
        startActivityForResult(invoke, consent, "vpnConsentResult")
        return
      }
      startService(args.routeId)
      val response = JSObject().apply {
        put("applied", true)
        put("platform", "android")
        put("requires_consent", false)
      }
      invoke.resolve(response)
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.vpnStart failed: ${t.message}")
      FieldTestFacts.consent(activity, "start_failed", t.javaClass.simpleName, null, null)
      invoke.reject(t.message ?: "vpnStart failed")
    }
  }

  @ActivityCallback
  fun vpnConsentResult(invoke: Invoke, result: ActivityResult) {
    val elapsed = if (consentAskedAt > 0L) SystemClock.elapsedRealtime() - consentAskedAt else -1L
    consentAskedAt = 0L
    val args = pendingStartArgs ?: run {
      invoke.reject("no pending start args")
      return
    }
    pendingStartArgs = null
    pendingInvoke = null
    if (result.resultCode != Activity.RESULT_OK) {
      val otherVpn = OtherVpn.up(activity)
      val v = ConsentVerdict.judge(elapsed, otherVpn, OtherVpn.alwaysOnOther(activity))
      Logger.warn("DaalPlatformPlugin.vpnStart: VPN permission not given (${v.code}, ${v.why}, $elapsed ms)")
      FieldTestFacts.consent(activity, v.what, v.why, elapsed, otherVpn)
      invoke.reject(v.code)
      return
    }
    try {
      startService(args.routeId)
      val response = JSObject().apply {
        put("applied", true)
        put("platform", "android")
        put("requires_consent", false)
      }
      invoke.resolve(response)
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.vpnStart (after consent) failed: ${t.message}")
      FieldTestFacts.consent(activity, "start_failed", t.javaClass.simpleName, elapsed, null)
      invoke.reject(t.message ?: "vpnStart post-consent failed")
    }
  }

  /**
   * Answers once the service's engine teardown for this stop has run
   * (DaalVpnService.awaitStopped, at most STOP_WAIT_MS), not when the
   * stop was merely sent: a panic wipe follows a Disconnect, and the
   * teardown must not reach the engine while the wipe shuts it down
   * (PANIC-WIPE-CRASH). The wait is on a thread of its own; `stopped`
   * says whether it finished in time.
   */
  @Command
  fun vpnStop(invoke: Invoke) {
    try {
      val ticket = DaalVpnService.stopTicket()
      val intent = Intent(activity, DaalVpnService::class.java).apply {
        action = DaalVpnService.ACTION_STOP
      }
      activity.startService(intent)
      Thread({
        val stopped = DaalVpnService.awaitStopped(ticket, DaalVpnService.STOP_WAIT_MS)
        if (!stopped) Logger.warn("DaalPlatformPlugin.vpnStop: the teardown did not finish in time")
        invoke.resolve(JSObject().apply {
          put("applied", true)
          put("platform", "android")
          put("stopped", stopped)
        })
      }, "daal-vpn-stop-wait").start()
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.vpnStop failed: ${t.message}")
      invoke.reject(t.message ?: "vpnStop failed")
    }
  }

  /**
   * Panic wipe (the shell's panic_wipe calls it, whatever the page did
   * first): forget the wish to stay connected, the watchdog job and the
   * "off" notification (StayOnStore.forget), so nothing reconnects or
   * shows Daal's name after the wipe.
   */
  @Command
  fun stayOnForget(invoke: Invoke) {
    try {
      StayOnStore.forget(activity.applicationContext)
      invoke.resolve(JSObject().apply { put("applied", true) })
    } catch (t: Throwable) {
      Logger.error("DaalPlatformPlugin.stayOnForget failed: ${t.javaClass.simpleName}")
      invoke.reject("stayOnForget failed")
    }
  }

  @Command
  fun vpnStatus(invoke: Invoke) {
    // While the engine's automatic connect is in charge it may have
    // moved to another route by itself; have the service look.
    DaalVpnService.pokeFollow()
    val response = JSObject().apply {
      put("connected", DaalVpnService.isConnected())
      // The route actually running, as the service last learned it from
      // the engine — not necessarily the one that was asked for.
      put("route_id", DaalVpnService.currentRouteId())
      put("platform", "android")
      put("auto", DaalVpnService.isAuto())
      // The VPN interface is up with nothing behind it (the engine ran
      // out of routes; the service is retrying): the page says so and
      // offers Disconnect.
      put("holding", DaalVpnService.isHolding())
      // The service is up and tells the engine about the phone's
      // network itself (from a start until the stop, connected or
      // not): the page keeps its own network_changed call to itself.
      put("running", DaalVpnService.isReportingNetwork())
      // The service has stopped, and the phone is still on the network
      // the engine was last told about: what the engine remembers "here"
      // is about this network, so the pages may keep the grades after a
      // Disconnect (lane B, wave 9). False while the service reports
      // (`running` already says that), on another network, on a VPN
      // default network, or when nothing is known. Read fresh on every
      // poll: a move makes it false at the next one.
      put(
        "network_same",
        try {
          !DaalVpnService.isReportingNetwork() &&
            NetworkWatch.sameNetwork(DaalVpnService.engineNetwork(), NetworkNow.facts(activity.applicationContext))
        } catch (_: Throwable) {
          false
        },
      )
      // F17-D: whether Daal is the phone's Always-on VPN (Android 10+,
      // while the service runs). Absent when it cannot be told.
      DaalVpnService.alwaysOn()?.let { put("always_on", it) }
      // The last switch that did not take (see SwitchPolicy.SwitchNote):
      // which route was asked for, which one the service stayed on, and
      // a closed code for why. Absent when there is nothing to say.
      DaalVpnService.lastSwitchNote()?.let { n ->
        put(
          "last_switch",
          JSObject().apply {
            put("route_id", n.requestedRouteId)
            put("kept_route_id", n.keptRouteId)
            put("outcome", n.outcome)
            put("reason", n.reason)
            put("auto", n.auto)
          },
        )
      }
    }
    invoke.resolve(response)
  }

  /**
   * F17-D: the system's VPN settings, where Daal can be made the
   * Always-on VPN (the gear next to Daal). Falls back to the wireless
   * settings on a phone without that screen.
   */
  @Command
  fun openVpnSettings(invoke: Invoke) {
    activity.runOnUiThread {
      val opened = openFirst(Intent(Settings.ACTION_VPN_SETTINGS), Intent(Settings.ACTION_WIRELESS_SETTINGS))
      invoke.resolve(JSObject().apply { put("opened", opened) })
    }
  }

  /**
   * F17-D (owner, 2026-12-11): ask Android to leave Daal out of battery
   * optimisation, so the watchdog job may restart the tunnel after a
   * kill on Android 12 and later. The system's own one-tap dialog when
   * it is offered; else the list of apps' battery settings. Answers
   * opened=false when Daal is already left out (nothing to ask).
   */
  @Command
  fun openBatterySettings(invoke: Invoke) {
    activity.runOnUiThread {
      val pm = activity.getSystemService(Context.POWER_SERVICE) as? PowerManager
      val exempt = try {
        pm?.isIgnoringBatteryOptimizations(activity.packageName) == true
      } catch (_: Throwable) {
        false
      }
      val opened = !exempt && openFirst(
        Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:${activity.packageName}")),
        Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS),
      )
      invoke.resolve(JSObject().apply { put("opened", opened) })
    }
  }

  /** Main thread. Start the first of [intents] the phone can open. */
  private fun openFirst(vararg intents: Intent): Boolean {
    for (i in intents) {
      try {
        activity.startActivity(i)
        return true
      } catch (_: Throwable) {
        // ActivityNotFoundException, SecurityException: try the next.
      }
    }
    return false
  }

  /** [routeId] null or empty = automatic connect (no extra is sent). */
  private fun startService(routeId: String?) {
    val intent = Intent(activity, DaalVpnService::class.java).apply {
      action = DaalVpnService.ACTION_START
      if (!routeId.isNullOrBlank()) putExtra(DaalVpnService.EXTRA_ROUTE_ID, routeId)
    }
    if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O) {
      activity.startForegroundService(intent)
    } else {
      activity.startService(intent)
    }
  }

  // ---- Optional add-ons, Google update channel, Path A (GoogleAuth.kt)

  private val googleAuth = GoogleAuth(activity) { invoke, request ->
    startIntentSenderForResult(invoke, request, "googleAuthorizeResult")
  }

  @Command
  fun googleAuthorize(invoke: Invoke) = googleAuth.authorize(invoke)

  @ActivityCallback
  fun googleAuthorizeResult(invoke: Invoke, result: ActivityResult) =
    googleAuth.onResult(invoke, result)

}

/** The page's own background (client-ui tokens.css --bg-deep), shown behind the system bars. */
private val PAGE_BACKGROUND = Color.rgb(0, 31, 40)
