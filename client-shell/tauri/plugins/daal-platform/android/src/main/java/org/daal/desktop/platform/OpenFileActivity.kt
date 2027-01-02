package org.daal.desktop.platform

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import app.tauri.Logger
import org.daal.desktop.vpn.forwardFlags

/**
 * The door "Open with Daal" and "Share to Daal" come in by. It shows
 * nothing: it passes the file on to MainActivity and ends.
 *
 * MainActivity is singleTask, but that alone does not keep Daal to one
 * window. An app that starts it with startActivityForResult (Google's
 * Files does, seen on Android 12, 2027-01-01) gets a second MainActivity
 * inside its OWN task while the first is still there, and the page can
 * only be attached to one: the person saw a white screen. This activity
 * may be created in any task. Its own start of MainActivity asks for no
 * result and sets NEW_TASK, so Android finds the running window and
 * hands it the file through onNewIntent, or makes it in Daal's own task.
 *
 * Only the file is passed on (action, type, one content URI) and only
 * the read grant, never the sender's other extras or flags. What is
 * taken is still decided by vpn/OpenedIntent.kt.
 *
 * Declared, with the intent filters, by tools/patch-android-manifest.sh.
 */
class OpenFileActivity : Activity() {
  override fun onCreate(savedInstanceState: Bundle?) {
    super.onCreate(savedInstanceState)
    try {
      startActivity(forwarded(intent))
    } catch (t: Throwable) {
      // The sender granted no read access, so it cannot be passed on.
      // Daal still opens, as it did when it could not read such a file.
      Logger.error("OpenFileActivity: file not passed on: ${t.javaClass.simpleName}")
      try {
        startActivity(toMain().addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
      } catch (t2: Throwable) {
        Logger.error("OpenFileActivity: ${t2.javaClass.simpleName}")
      }
    }
    // Theme.NoDisplay: must be finished before onResume.
    finish()
  }

  private fun toMain() = Intent().setClassName(packageName, "org.daal.desktop.MainActivity")

  private fun forwarded(from: Intent): Intent {
    val to = toMain().setAction(from.action).setDataAndType(from.data, from.type)
    streamOf(from)?.let { to.putExtra(Intent.EXTRA_STREAM, it) }
    to.flags = forwardFlags(from.flags)
    return to
  }

  private fun streamOf(from: Intent): Uri? =
    if (Build.VERSION.SDK_INT >= 33) {
      from.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
    } else {
      @Suppress("DEPRECATION")
      from.getParcelableExtra<android.os.Parcelable>(Intent.EXTRA_STREAM) as? Uri
    }
}
