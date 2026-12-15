package org.daal.desktop.platform

import android.Manifest
import android.app.Activity
import android.content.ContentValues
import android.content.Context
import android.content.pm.PackageManager
import android.media.MediaScannerConnection
import android.os.Build
import android.os.Environment
import android.os.Looper
import android.provider.MediaStore
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.Keep
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import app.tauri.Logger
import org.daal.desktop.vpn.freeName
import org.daal.desktop.vpn.savedName
import java.io.File
import java.lang.ref.WeakReference
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * Copy a staged file into the public Downloads collection and say the
 * name it was stored under (PB-3).
 *
 * MediaStore keeps the requested DISPLAY_NAME only when no file of that
 * name is there; otherwise it stores a de-duplicated one ("x (1).y").
 * The older MainActivity.saveToDownloads (written by
 * tools/patch-android-mainactivity.sh) answered only true/false, so the
 * screen named the file it had asked for. This one reads the stored
 * name back. Called from Rust via JNI (src-tauri/src/lib.rs,
 * `save_path_to_downloads`), signature (String,String)String; null =
 * not saved (nothing is left half-written: the pending entry is
 * deleted).
 *
 * Android 7, 8 and 9 (API 24-28) have no MediaStore.Downloads. There
 * the file is written straight into the public Download folder, which
 * needs WRITE_EXTERNAL_STORAGE (declared with maxSdkVersion 28 by
 * tools/patch-android-manifest.sh). The first save asks for it with the
 * system's dialog; refused, the save answers null like any other
 * failure. The name is chosen the way MediaStore would ("x (1).y"), so
 * an earlier file is never written over, and the media scanner is told
 * so the file shows in Downloads and in file pickers.
 *
 * The application context and the activity are set by
 * DaalPlatformPlugin.load.
 */
@Keep
object DownloadsSaver {
  @Volatile
  @JvmStatic
  var context: Context? = null

  @Volatile
  private var activityRef: WeakReference<Activity>? = null

  fun setActivity(activity: Activity) {
    activityRef = WeakReference(activity)
  }

  @Keep
  @JvmStatic
  fun save(path: String, displayName: String): String? {
    val ctx = context ?: return null
    if (Build.VERSION.SDK_INT < 29) return saveToDownloadFolder(ctx, path, displayName)
    val resolver = ctx.contentResolver
    return try {
      val values = ContentValues().apply {
        put(MediaStore.Downloads.DISPLAY_NAME, displayName)
        put(MediaStore.Downloads.MIME_TYPE, "application/octet-stream")
        put(MediaStore.Downloads.IS_PENDING, 1)
      }
      val collection = MediaStore.Downloads.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
      val uri = resolver.insert(collection, values) ?: return null
      try {
        val out = resolver.openOutputStream(uri) ?: throw java.io.IOException("no output stream")
        out.use { sink -> File(path).inputStream().use { it.copyTo(sink) } }
        values.clear()
        values.put(MediaStore.Downloads.IS_PENDING, 0)
        resolver.update(uri, values, null, null)
      } catch (t: Throwable) {
        try {
          resolver.delete(uri, null, null)
        } catch (_: Throwable) {
        }
        return null
      }
      val stored = try {
        resolver.query(uri, arrayOf(MediaStore.Downloads.DISPLAY_NAME), null, null, null)?.use { c ->
          if (c.moveToFirst()) c.getString(0) else null
        }
      } catch (_: Throwable) {
        null
      }
      savedName(displayName, stored)
    } catch (_: Throwable) {
      null
    }
  }

  // ---- Android 7-9 (API 24-28) ------------------------------------------

  /** How long a save waits for the person to answer the permission dialog. */
  private const val ASK_TIMEOUT_SECONDS = 120L

  /** One permission dialog at a time, however many saves arrive. */
  private val askLock = Any()

  private fun saveToDownloadFolder(ctx: Context, path: String, displayName: String): String? {
    if (!mayWrite(ctx)) return null
    return try {
      @Suppress("DEPRECATION")
      val dir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
      if (!dir.isDirectory && !dir.mkdirs()) return null
      // Take the name with createNewFile, which fails if another save got
      // there first, and pick again then.
      var name: String? = null
      for (attempt in 0 until 3) {
        val n = freeName(displayName) { File(dir, it).exists() } ?: return null
        if (File(dir, n).createNewFile()) {
          name = n
          break
        }
      }
      if (name == null) return null
      val file = File(dir, name)
      var written = false
      try {
        File(path).inputStream().use { input -> file.outputStream().use { input.copyTo(it) } }
        written = true
      } finally {
        // Nothing half-written is left behind.
        if (!written) file.delete()
      }
      MediaScannerConnection.scanFile(ctx, arrayOf(file.absolutePath), arrayOf("application/octet-stream"), null)
      name
    } catch (t: Throwable) {
      Logger.error("DownloadsSaver: save to the Download folder failed: ${t.javaClass.simpleName}")
      null
    }
  }

  private fun granted(ctx: Context): Boolean =
    ContextCompat.checkSelfPermission(ctx, Manifest.permission.WRITE_EXTERNAL_STORAGE) ==
      PackageManager.PERMISSION_GRANTED

  /**
   * Whether Daal may write to the shared Download folder, asking with
   * the system's dialog when it may not yet. The save waits for the
   * answer; called on the main thread it cannot wait (the answer comes
   * on that thread), so it asks and answers false, and the next save
   * finds the permission given.
   *
   * The wait also ends when the activity is destroyed (memory pressure
   * while the dialog is up): its answer would go to the new activity,
   * never to this callback, and the saves run on the web view's bridge
   * thread, so every screen would hang until the timeout.
   */
  private fun mayWrite(ctx: Context): Boolean {
    if (granted(ctx)) return true
    val activity = activityRef?.get()
      ?.takeUnless { it.isFinishing || it.isDestroyed } as? ComponentActivity ?: return false
    if (Looper.myLooper() == Looper.getMainLooper()) {
      ask(activity) { }
      return false
    }
    synchronized(askLock) {
      if (granted(ctx)) return true
      val answered = CountDownLatch(1)
      val gone = LifecycleEventObserver { _, event ->
        if (event == Lifecycle.Event.ON_DESTROY) answered.countDown()
      }
      activity.runOnUiThread {
        activity.lifecycle.addObserver(gone)
        if (activity.isDestroyed) answered.countDown() else ask(activity) { answered.countDown() }
      }
      try {
        if (!answered.await(ASK_TIMEOUT_SECONDS, TimeUnit.SECONDS)) return false
        return granted(ctx)
      } finally {
        activity.runOnUiThread { activity.lifecycle.removeObserver(gone) }
      }
    }
  }

  /** Show the system's permission dialog; `done` runs once it is answered, or at once when it cannot be shown. */
  private fun ask(activity: ComponentActivity, done: () -> Unit) {
    try {
      var launcher: ActivityResultLauncher<String>? = null
      // Registered without a lifecycle owner, so it can be made after the
      // activity started; it is removed again once answered.
      launcher = activity.activityResultRegistry.register(
        "org.daal.desktop.platform.DownloadsSaver.write",
        ActivityResultContracts.RequestPermission(),
      ) {
        launcher?.unregister()
        done()
      }
      launcher.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE)
    } catch (t: Throwable) {
      Logger.error("DownloadsSaver: could not ask for storage: ${t.javaClass.simpleName}")
      done()
    }
  }
}
