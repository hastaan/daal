#!/usr/bin/env bash
# tools/patch-android-mainactivity.sh — restores Daal's custom
# MainActivity.kt into the Tauri-generated Android project.
#
# `tauri android init` regenerates a vanilla MainActivity.kt that only
# calls enableEdgeToEdge(). Daal's shell needs two additions the Rust
# side depends on (client-shell/tauri/src-tauri/src/lib.rs):
#
#   - a static `instance` holder set in onCreate, and
#   - a static `shareFile(path, mime, title)` invoked over JNI to export
#     a relay pack .sbp via the system share sheet.
#
#   - (wave 10) a re-created activity reloads the Android plugins into
#     its own PluginManager (reloadPlugins), and a system relaunch the
#     manifest cannot declare marks the process's page broken
#     (org.daal.desktop.vpn.PageGuard, in the daal-platform plugin, ends
#     the process once no VPN and no publisher work would be lost).
#
# Without this patch the "Send relay pack" button throws
# `NoSuchMethodError: MainActivity.shareFile`. Because
# src-tauri/gen/android is gitignored and regenerated between sessions,
# this script is the durable source of truth — run it after
# `tauri android init`, before `tauri android build`.
#
# Sibling patches that must also run after `tauri android init`:
#   tools/patch-android-manifest.sh  (CAMERA permission — the QR-scan lane;
#                                     the "Open with Daal" intent filters)
#   tools/patch-android-icons.sh     (app icon)
#   tools/patch-android-signing.sh   (release signingConfig)
#
# Idempotent: rewrites the files to the canonical content every run.

# THE APP OUTLIVES ITS ACTIVITY (wave 10, ACTIVITY-EXIT-KILLS-VPN). The
# shell prevents the process exit when the activity is destroyed (lib.rs,
# `.run(...)`), so the VPN service and the engine keep running, and a
# later activity re-attaches a page to the running app (lib.rs,
# reattach_ui). Tauri loads every Android plugin into the FIRST
# activity's PluginManager only (tauri plugin/mobile.rs,
# register_android_plugin); a new activity's manager would answer
# "Plugin X not initialized". So MainActivity.reloadPlugins loads them
# again into every later activity. ITS LIST (PLUGINS below) MUST NAME
# EVERY register_android_plugin that Tauri and the plugins make:
#   "path"          app.tauri.PathPlugin           tauri src/path/plugin.rs
#   "app"           app.tauri.AppPlugin            tauri src/app/plugin.rs
#   "dialog"        app.tauri.dialog.DialogPlugin  tauri-plugin-dialog src/mobile.rs
#   "opener"        app.tauri.opener.OpenerPlugin  tauri-plugin-opener src/lib.rs
#   "daal-platform" org.daal.desktop.platform.DaalPlatformPlugin
#                                                  plugins/daal-platform/src/mobile.rs
# Adding an Android plugin (tauri-plugin-fs, say) means adding it here, or
# it fails with "Plugin X not initialized", and only after a re-created
# activity. `grep -rn register_android_plugin` over the vendored crates
# in Cargo.lock finds them.

set -euo pipefail

ROOT="${ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
APP_DIR="${APP_DIR:-$ROOT/client-shell/tauri/src-tauri/gen/android/app}"
PKG_DIR="$APP_DIR/src/main/java/org/daal/desktop"
MAIN_ACTIVITY="${MAIN_ACTIVITY:-$PKG_DIR/MainActivity.kt}"
DAAL_KEYSTORE="${DAAL_KEYSTORE:-$PKG_DIR/DaalKeystore.kt}"
PROGUARD_KEEP="${PROGUARD_KEEP:-$APP_DIR/proguard-daal.pro}"

if [ ! -d "$(dirname "$MAIN_ACTIVITY")" ]; then
  echo "FATAL: $(dirname "$MAIN_ACTIVITY") not found (run \`tauri android init\` first)" >&2
  exit 1
fi

cat > "$MAIN_ACTIVITY" <<'KOTLIN'
package org.daal.desktop

import android.content.Intent
import android.os.Bundle
import android.util.Log
import androidx.activity.enableEdgeToEdge
import androidx.annotation.Keep
import androidx.core.content.FileProvider
import org.daal.desktop.vpn.PageGuard
import java.io.File

class MainActivity : TauriActivity() {
  override fun onCreate(savedInstanceState: Bundle?) {
    enableEdgeToEdge()
    super.onCreate(savedInstanceState)
    instance = this
    // The first activity of the process gets its plugins from Tauri.
    // A later one (the app kept running after the last activity was
    // destroyed: Recents swipe, "Don't keep activities", a reclaim) gets
    // them here, before its web view exists: the page is attached by
    // the Rust side (reattach_ui) through the UI looper, so only after
    // this onCreate returns, and PluginManager.onWebViewCreated then
    // calls load(webView) on each.
    if (uiStarted) reloadPlugins() else uiStarted = true
    // Android relaunched the activity for a change the manifest cannot
    // declare (Android 12+: a resource overlay change, such as a new
    // wallpaper with the colour palette on). It runs the old onDestroy
    // and this onCreate in ONE main-thread message, so this activity's
    // wry main pipe is registered before the old activity's OnDestroy
    // message is read: the new pipe reads it, unregisters itself, and
    // every page of this process stays blank from then on (one message
    // out of step). Nothing here can put that right (the message is
    // wry's; tools/patch-android-manifest.sh avoids every relaunch it can
    // declare). So the process is marked broken for good, and PageGuard
    // ends it as soon as that loses nothing: no VPN service running
    // (ending it would drop the tunnel and let traffic out directly) and
    // no publisher work running (ending a relay build mid-run can leave a
    // paid server behind). It decides again at every open (here), when
    // the VPN service stops after a Disconnect, and every few seconds
    // while only work keeps it.
    if (relaunching) {
      relaunching = false
      PageGuard.markBroken()
      Log.e("DaalMain", "activity relaunched by the system: the page cannot attach")
    }
    if (PageGuard.broken) PageGuard.endIfSafe(this, "open")
  }

  /**
   * Load every Android plugin into this activity's PluginManager, as
   * Tauri's register_android_plugin does for the first activity (an
   * (Activity) constructor, config "null": tauri.conf.json sets no
   * plugin config). By reflection, so this file needs no compile-time
   * dependency on the dialog and opener modules; R8 keeps the
   * constructors (tauri's proguard rules keep every @TauriPlugin class).
   */
  private fun reloadPlugins() {
    for ((name, cls) in PLUGINS) {
      try {
        val p = Class.forName(cls).getConstructor(android.app.Activity::class.java)
          .newInstance(this) as app.tauri.plugin.Plugin
        pluginManager.load(null, name, p, "null")
      } catch (t: Throwable) {
        Log.w("DaalMain", "plugin $name not reloaded: ${t.javaClass.simpleName}")
      }
    }
    Log.i("DaalMain", "activity re-created: plugins reloaded")
  }

  override fun onDestroy() {
    if (instance === this) instance = null
    // A relaunch: the next onCreate runs in this same message and marks
    // the page broken (PageGuard).
    if (isChangingConfigurations) relaunching = true
    super.onDestroy()
  }

  // "Open with Daal" / "Share to Daal": the activity is singleTask
  // (tools/patch-android-manifest.sh), so a file opened or shared while
  // Daal runs comes here. TauriActivity hands it to every plugin; the
  // daal-platform plugin's onNewIntent holds it for the page
  // (platform/OpenedFiles.kt, durable source, not in gen/). setIntent
  // keeps getIntent() on the newest intent, as Android recommends for
  // singleTask, so nothing reads the launch intent's file again.
  override fun onNewIntent(intent: Intent) {
    super.onNewIntent(intent)
    setIntent(intent)
  }

  companion object {
    // True once an activity of this process was created (main thread
    // only). The Rust side keeps the same fact (lib.rs, UI_STARTED):
    // both flip on the process's first activity.
    private var uiStarted = false

    // Set by an onDestroy that Android will follow with a new onCreate
    // in the same message (isChangingConfigurations); main thread only.
    // The process's lasting mark is PageGuard.broken.
    private var relaunching = false

    // Every Android plugin Tauri and the plugins register (name, class).
    // MUST match every register_android_plugin call: tauri
    // src/path/plugin.rs and src/app/plugin.rs, tauri-plugin-dialog
    // src/mobile.rs, tauri-plugin-opener src/lib.rs, and
    // plugins/daal-platform/src/mobile.rs. Add a plugin here when one is
    // added to the app (see tools/patch-android-mainactivity.sh).
    private val PLUGINS = listOf(
      "path" to "app.tauri.PathPlugin",
      "app" to "app.tauri.AppPlugin",
      "dialog" to "app.tauri.dialog.DialogPlugin",
      "opener" to "app.tauri.opener.OpenerPlugin",
      "daal-platform" to "org.daal.desktop.platform.DaalPlatformPlugin",
    )

    // Set on create so the JNI-invoked static shareFile() below can
    // reach a live Context to start the share chooser from. The Rust
    // side (client-shell/tauri/src-tauri/src/lib.rs) calls this static
    // method to export the relay pack .sbp via the system share sheet.
    //
    // @Keep + the proguard-daal.pro rule this script also writes are
    // BOTH required: the release build minifies (R8), and shareFile is
    // reached only by JNI reflection, so without an explicit keep R8
    // strips/renames it and the Rust call throws NoSuchMethodError.
    @JvmStatic
    var instance: MainActivity? = null

    // shareFile(path, mime, title): grant a content:// URI over the
    // app FileProvider and launch an ACTION_SEND chooser. Called from
    // Rust via JNI (signature (String,String,String)V). Throws (as a
    // Java exception surfaced to the Rust caller) if no Activity is
    // live or the file cannot be shared.
    @Keep
    @JvmStatic
    fun shareFile(path: String, mime: String, title: String) {
      val activity = instance
        ?: throw IllegalStateException("shareFile: no live MainActivity")
      val file = File(path)
      val uri = FileProvider.getUriForFile(
        activity,
        activity.packageName + ".fileprovider",
        file,
      )
      val send = Intent(Intent.ACTION_SEND).apply {
        type = mime
        putExtra(Intent.EXTRA_STREAM, uri)
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
      }
      val chooser = Intent.createChooser(send, title).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
      }
      activity.startActivity(chooser)
    }

    // copyContentUriToFile(uri, destPath): stream the content:// URI
    // the system file picker returned into a local file the Rust side
    // can read (src-tauri/src/lib.rs, .sbp/.sbpx import). Returns true
    // on success. Called from Rust via JNI (signature
    // (String,String)Z).
    @Keep
    @JvmStatic
    fun copyContentUriToFile(uriString: String, destPath: String): Boolean {
      val activity = instance ?: return false
      return try {
        val uri = android.net.Uri.parse(uriString)
        val input = activity.contentResolver.openInputStream(uri)
          ?: return false
        input.use { source ->
          File(destPath).outputStream().use { sink -> source.copyTo(sink) }
        }
        true
      } catch (_: Throwable) {
        false
      }
    }
  }
}
KOTLIN

# DaalKeystore.kt — AndroidKeyStore-backed device wrapping key (DWK).
# The Rust device-custody layer (src-tauri/src/custody.rs) JNI-calls the
# static getOrCreateDwk()/isHardwareBacked(); this class was hand-added
# to the gitignored gen/ tree in a past session and lost on re-init,
# so a clean build threw ClassNotFoundException: DaalKeystore when the
# recipient identity was created. A random 32-byte DWK is generated
# once, sealed with an AndroidKeyStore AES-256-GCM key, persisted, and
# returned on subsequent calls.
cat > "$DAAL_KEYSTORE" <<'KOTLIN'
package org.daal.desktop

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import androidx.annotation.Keep
import java.io.File
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec

// Device wrapping key (DWK) custody, called from Rust via JNI
// (src-tauri/src/custody.rs). A 32-byte DWK is generated once and
// sealed at rest with a non-exportable AndroidKeyStore AES-256-GCM
// key; getOrCreateDwk() returns the plaintext DWK to the caller.
@Keep
object DaalKeystore {
    private const val ANDROID_KEYSTORE = "AndroidKeyStore"
    private const val WRAPPER_ALIAS = "daal_dwk_wrapper_v1"
    private const val DWK_LEN = 32
    private const val IV_LEN = 12
    private const val TAG_BITS = 128
    private const val WRAP_FILENAME = "daal_dwk_v1.bin"

    private fun appContext(): Context =
        MainActivity.instance?.applicationContext
            ?: throw IllegalStateException("DaalKeystore: no application context (activity not started)")

    private fun wrapperKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (ks.getKey(WRAPPER_ALIAS, null) as? SecretKey)?.let { return it }
        val kg = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        kg.init(
            KeyGenParameterSpec.Builder(
                WRAPPER_ALIAS,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return kg.generateKey()
    }

    @Keep
    @JvmStatic
    fun getOrCreateDwk(): ByteArray {
        val f = File(appContext().filesDir, WRAP_FILENAME)
        val key = wrapperKey()
        if (f.exists()) {
            val blob = f.readBytes()
            val iv = blob.copyOfRange(0, IV_LEN)
            val ct = blob.copyOfRange(IV_LEN, blob.size)
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BITS, iv))
            return cipher.doFinal(ct)
        }
        val dwk = ByteArray(DWK_LEN).also { SecureRandom().nextBytes(it) }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key)
        val iv = cipher.iv
        val ct = cipher.doFinal(dwk)
        val tmp = File.createTempFile("dwk", ".tmp", appContext().filesDir)
        tmp.writeBytes(iv + ct)
        if (!tmp.renameTo(f)) {
            tmp.copyTo(f, overwrite = true)
            tmp.delete()
        }
        return dwk
    }

    @Keep
    @JvmStatic
    fun isHardwareBacked(): Boolean {
        return try {
            val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            val key = ks.getKey(WRAPPER_ALIAS, null) as? SecretKey ?: return false
            val factory = SecretKeyFactory.getInstance(key.algorithm, ANDROID_KEYSTORE)
            val info = factory.getKeySpec(key, KeyInfo::class.java) as KeyInfo
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                info.securityLevel == KeyProperties.SECURITY_LEVEL_TRUSTED_ENVIRONMENT ||
                    info.securityLevel == KeyProperties.SECURITY_LEVEL_STRONGBOX
            } else {
                @Suppress("DEPRECATION")
                info.isInsideSecureHardware
            }
        } catch (_: Throwable) {
            false
        }
    }
}
KOTLIN

# R8 keep rules — the app build.gradle.kts pulls in every **/*.pro
# under app/ via fileTree("."), so this file is picked up
# automatically. Keeps the JNI-reached members of MainActivity
# (shareFile + instance) and the whole DaalKeystore object, all of
# which are reached only by reflection and would otherwise be stripped
# or renamed by the release R8 pass.
cat > "$PROGUARD_KEEP" <<'PROGUARD'
# Daal: keep JNI-invoked Android members. Written by
# tools/patch-android-mainactivity.sh. Without these the release R8
# pass strips the reflection-only entrypoints and the Rust shell fails
# with NoSuchMethodError / ClassNotFoundException.
-keep class org.daal.desktop.MainActivity {
    public static void shareFile(java.lang.String, java.lang.String, java.lang.String);
    public static boolean copyContentUriToFile(java.lang.String, java.lang.String);
    public static *** instance;
    public static *** getInstance();
    public static void setInstance(***);
}
-keep class org.daal.desktop.DaalKeystore { *; }
# "Open with Daal" / "Share to Daal" and the text share sheet: reached
# from Rust by JNI (src-tauri/src/opened.rs). The plugin's consumer rules
# say the same; kept here too so a plugin built without them still works.
-keep class org.daal.desktop.platform.OpenedFiles { *; }
-keep class org.daal.desktop.platform.ShareText { *; }
PROGUARD

echo "==> patched $MAIN_ACTIVITY"
echo "==> wrote $DAAL_KEYSTORE"
echo "==> wrote $PROGUARD_KEEP"
