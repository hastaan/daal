package org.daal.desktop.vpn

// The name a file saved to Downloads was actually stored under (PB-3),
// kept free of Android types for the plain-JVM tests. MediaStore may
// store a different name than the one asked for ("x (1).daalbackup"
// when "x.daalbackup" exists): the screen must name the file that is
// there. Used by platform/DownloadsSaver.

/** The stored name if MediaStore reported one, else the one asked for. */
fun savedName(requested: String, stored: String?): String {
  val s = stored?.trim().orEmpty()
  return if (s.isEmpty() || s.contains('/') || s.contains('\u0000')) requested else s
}

/**
 * The name to save `requested` under in a folder where `taken` says
 * which names are in use: the name itself when it is free, else
 * "name (1).ext", "name (2).ext" … as MediaStore picks one on Android 10
 * and later, so a file saved on Android 7-9 is never written over one
 * already there. null for a name that is not a plain file name, or when
 * `limit` numbers are all taken.
 */
fun freeName(requested: String, limit: Int = 999, taken: (String) -> Boolean): String? {
  if (requested.isBlank() || requested == "." || requested == ".." ||
    requested.contains('/') || requested.contains('\u0000')
  ) return null
  if (!taken(requested)) return requested
  // The extension is the part after the last dot, unless that dot starts
  // the name (".daalbackup" has a name and no extension).
  val dot = requested.lastIndexOf('.')
  val stem = if (dot > 0) requested.substring(0, dot) else requested
  val ext = if (dot > 0) requested.substring(dot) else ""
  for (i in 1..limit) {
    val name = "$stem ($i)$ext"
    if (!taken(name)) return name
  }
  return null
}
