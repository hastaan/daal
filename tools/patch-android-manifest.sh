#!/usr/bin/env bash
# tools/patch-android-manifest.sh — declares the permissions Daal's
# Android shell needs into the Tauri-generated AndroidManifest.xml.
#
# WHY THIS EXISTS
#
# The QR-receive lane (client-ui/src/recipient/RecipientImport.tsx) opens
# in camera mode and calls getUserMedia({video}). On Android that reaches
# the generated RustWebChromeClient.onPermissionRequest, which calls
#   permissionLauncher.launch([Manifest.permission.CAMERA])
# Android returns DENIED IMMEDIATELY, WITHOUT SHOWING A DIALOG, for any
# permission the manifest never declared. So without this patch the
# camera lane cannot work at all — and it fails in the worst possible
# way: the UI classifies the rejection as "denied", then after a retry as
# "blocked", and tells the user to fix it in Settings → Apps → Daal →
# Permissions → Camera. That entry does not exist for a permission that
# was never requested, so the instruction is impossible to follow.
#
# `tauri android init` writes a stock manifest with only INTERNET, and
# src-tauri/gen/android is gitignored and regenerated between sessions,
# so this script — not the generated file — is the durable source of
# truth. Run it after `tauri android init`, before `tauri android build`,
# alongside patch-android-mainactivity.sh and patch-android-signing.sh.
#
# Idempotent: re-running makes no further change.

# WIRED INTO THE BUILD, not left to memory.
#
# gen/android is generated and gitignored, so every patch in tools/patch-android-*
# is undone by `tauri android init` and by any clean checkout. Until 2026-08-18
# nothing ran them: `npm run android:build` was bare `tauri android build`, and
# the four scripts were documented in handovers only.
#
# For THIS script the failure is silent and cruel: without the CAMERA
# declaration Android denies getUserMedia with no dialog at all, the QR scanner
# reports "blocked", and the app then instructs the user to open
# Settings -> Apps -> Daal -> Permissions -> Camera, where Daal has no Camera
# entry because the permission was never declared. A confident, impossible
# instruction.
#
# `npm run android:patch` runs all four and is chained into android:dev;
# tools/release/build-apk.sh (what `npm run android:build` now runs) runs
# them before every APK build. Keep every one of them idempotent so
# re-running is free.

set -euo pipefail

ROOT="${ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
MANIFEST="${MANIFEST:-$ROOT/client-shell/tauri/src-tauri/gen/android/app/src/main/AndroidManifest.xml}"

if [ ! -f "$MANIFEST" ]; then
  echo "FATAL: $MANIFEST not found (run \`tauri android init\` first)" >&2
  exit 1
fi

changed=0

add_line_after_internet() {
  # $1 = literal XML line to ensure is present, $2 = grep -F needle
  if grep -qF "$2" "$MANIFEST"; then
    return 0
  fi
  # Anchor on the INTERNET permission the generator always emits, so the
  # insert point does not depend on line numbers.
  if ! grep -qF 'android.permission.INTERNET' "$MANIFEST"; then
    echo "FATAL: no INTERNET permission line to anchor on in $MANIFEST" >&2
    exit 1
  fi
  python3 - "$MANIFEST" "$1" <<'PY'
import sys
path, line = sys.argv[1], sys.argv[2]
src = open(path, encoding='utf-8').read()
needle = '<uses-permission android:name="android.permission.INTERNET" />'
idx = src.index(needle) + len(needle)
open(path, 'w', encoding='utf-8').write(src[:idx] + '\n' + line + src[idx:])
PY
  changed=1
}

# The camera itself. Declared so the runtime request can actually prompt.
add_line_after_internet \
  '    <uses-permission android:name="android.permission.CAMERA" />' \
  'android.permission.CAMERA'

# required="false" keeps the app installable on cameraless devices (and
# on Android TV, which this manifest already targets via leanback). The
# QR lane has a Paste-frames mode that needs no camera, so a missing
# camera must not make the app uninstallable.
add_line_after_internet \
  '    <uses-feature android:name="android.hardware.camera" android:required="false" />' \
  'android.hardware.camera'

# Save to Downloads on Android 7, 8 and 9. Android 10 and later save
# through MediaStore and need no permission; before that the file is
# written into the shared Download folder, which needs this one
# (platform/DownloadsSaver.kt asks for it, once, with the system's
# dialog). maxSdkVersion="28" keeps it off newer phones entirely: no
# entry in their settings, no dialog.
add_line_after_internet \
  '    <uses-permission android:name="android.permission.WRITE_EXTERNAL_STORAGE" android:maxSdkVersion="28" />' \
  'android.permission.WRITE_EXTERNAL_STORAGE'

# "Open with Daal" and "Share to Daal" (UI spec G.1, X-13).
#
# A person inside Iran gets their file in Telegram or WhatsApp. Without
# these filters Daal is not offered when they tap it, and the only way in
# is Save -> open Daal -> Add my file -> Choose a file -> Downloads -> the
# file (I-1, 9 taps). With them it is: tap the file, Daal (4).
#
# The filters only bring the file to the page. NOTHING IS IMPORTED: the
# daal-platform plugin holds it (platform/OpenedFiles.kt; which intents
# are taken is decided in vpn/OpenedIntent.kt), the page takes it with
# `take_opened_file` and shows it, and the person decides.
#
# They are on an activity of their own, platform/OpenFileActivity, which
# shows nothing and passes the file on to MainActivity. On MainActivity
# itself they gave a white page (2027-01-01): an app that opens the file
# with startActivityForResult, as Google's Files does, gets a second
# MainActivity inside its own task, singleTask or not, and the page can
# only be attached to one. MainActivity stays singleTask (enforced below),
# so a file passed on while Daal runs reaches onNewIntent and arrives as
# the `daal://opened-file` event.
#
#   1. VIEW of a content:// URI whose name ends in .sbpx / .sbp, any type.
#      pathPattern is not a real regex (".*" does not backtrack over a
#      dot), so the usual one-to-four-dots ladder is listed.
#   2. VIEW of a content:// URI typed application/octet-stream, any name:
#      messengers hand over a URI with no file name in it, typed as the
#      sender typed it (Daal's own share sheet sends octet-stream).
#   3. SEND of one file typed application/octet-stream (messenger "Share").
#
# There is NO SEND of text/plain (decision 3, UX-15, 2026-12-05). With it
# Daal sat in the share menu of every app, so the name and icon showed
# whenever the person shared any text at all. Being seen to have the app
# is itself a risk in Iran. A Daal file sent as text in a chat can still
# be copied and pasted into Daal's own add screen. The check at the end of this
# script fails if a text/plain filter comes back.
#
# file:// is not listed: no app may send one since Android 7, and the
# plugin refuses it (it would be read with Daal's own rights).
#
# The block sits between BEGIN/END markers and is rewritten on every run,
# so a change here reaches a manifest an earlier run patched.
open_with_out="$(python3 - "$MANIFEST" <<'PY'
import re, sys
path = sys.argv[1]
src = open(path, encoding='utf-8').read()
orig = src

# Wave 10 (ACTIVITY-EXIT-KILLS-VPN): the app outlives its activity, and a
# new activity re-attaches a page to the running app. A configuration
# change Android relaunches the activity for runs the old onDestroy and
# the new onCreate in ONE main-thread message; the new activity's wry
# main pipe then takes the old activity's pending OnDestroy and
# unregisters itself: a blank page. So the activity is never relaunched
# for a configuration change: every kind is listed here (the generator's
# list plus density, fontScale, layoutDirection, navigation, touchscreen,
# colorMode, mcc, mnc, fontWeightAdjustment — Android 12's Bold text and
# Samsung's bold font — and grammaticalGender, Android 14) and the WebView
# adapts in place. A relaunch no manifest can declare (an Android 12+
# resource overlay change) is handled in MainActivity
# (tools/patch-android-mainactivity.sh, afterSameMessageRelaunch).
CONFIG_CHANGES = ('orientation|keyboardHidden|keyboard|screenSize|locale|smallestScreenSize|'
                  'screenLayout|uiMode|density|fontScale|layoutDirection|navigation|touchscreen|'
                  'colorMode|mcc|mnc|fontWeightAdjustment|grammaticalGender')

BEGIN = '<!-- daal:open-with BEGIN (tools/patch-android-manifest.sh) -->'
END = '<!-- daal:open-with END -->'
OPENER = 'org.daal.desktop.platform.OpenFileActivity'
A = ' ' * 8    # inside <application>
I = ' ' * 12   # inside <activity>
J = ' ' * 16   # inside <intent-filter>

def data(attr, value):
    return '%s<data android:%s="%s" />' % (J, attr, value)

def intent_filter(action, datas):
    return '\n'.join(
        ['%s<intent-filter>' % I,
         '%s<action android:name="android.intent.action.%s" />' % (J, action),
         '%s<category android:name="android.intent.category.DEFAULT" />' % J]
        + datas
        + ['%s</intent-filter>' % I])

# In the manifest a literal dot in a pathPattern is written "\\." .
patterns = []
for ext in ('sbpx', 'sbp'):
    for dots in range(4):
        patterns.append('.*' + '\\\\..*' * dots + '\\\\.' + ext)

block = '\n'.join([
    BEGIN,
    A + '<activity',
    I + 'android:name="%s"' % OPENER,
    I + 'android:exported="true"',
    I + 'android:excludeFromRecents="true"',
    I + 'android:noHistory="true"',
    I + 'android:taskAffinity=""',
    I + 'android:theme="@android:style/Theme.NoDisplay">',
    intent_filter('VIEW', [data('scheme', 'content'), data('host', '*'), data('mimeType', '*/*')]
                  + [data('pathPattern', p) for p in patterns]),
    intent_filter('VIEW', [data('scheme', 'content'), data('mimeType', 'application/octet-stream')]),
    intent_filter('SEND', [data('mimeType', 'application/octet-stream')]),
    A + '</activity>',
    A + END,
])

# The main activity's opening tag; make it singleTask, and keep it across
# every configuration change (CONFIG_CHANGES below).
m = re.search(r'<activity\b[^>]*android:name="\.MainActivity"[^>]*>', src, re.S)
if not m:
    sys.stderr.write('FATAL: no .MainActivity <activity> in %s\n' % path)
    sys.exit(1)
tag = m.group(0)
if 'android:launchMode=' in tag:
    new_tag = re.sub(r'android:launchMode="[^"]*"', 'android:launchMode="singleTask"', tag)
else:
    new_tag = tag.replace('<activity', '<activity\n            android:launchMode="singleTask"', 1)
if 'android:configChanges=' in new_tag:
    new_tag = re.sub(r'android:configChanges="[^"]*"', 'android:configChanges="%s"' % CONFIG_CHANGES, new_tag)
else:
    new_tag = new_tag.replace('<activity', '<activity\n            android:configChanges="%s"' % CONFIG_CHANGES, 1)
src = src[:m.start()] + new_tag + src[m.start() + len(tag):]

# Out with the block an earlier run wrote (inside .MainActivity until
# 2027-01-01), then in again after .MainActivity.
if BEGIN in src:
    b = src.index(BEGIN)
    e = src.index(END, b) + len(END)
    src = src[:b].rstrip() + src[e:]
close = src.index('</activity>', m.start()) + len('</activity>')
src = src[:close] + '\n' + A + block + src[close:]

if src != orig:
    open(path, 'w', encoding='utf-8').write(src)
    print('changed')
PY
)" || exit 1
[ "$open_with_out" = "changed" ] && changed=1

if [ "$changed" -eq 1 ]; then
  echo "patched: $MANIFEST"
else
  echo "already current: $MANIFEST"
fi

# The FileProvider's paths (@xml/file_paths, which the generated manifest's
# <provider android:authorities="${applicationId}.fileprovider"> names).
#
# MainActivity.shareFile hands a file to the share sheet through that
# provider, and FileProvider refuses any file outside the roots listed
# here ("Failed to find configured root"). The generator lists only the
# cache and external storage. Daal's own files live in the app's files
# directory, under the state directory <filesDir>/daal:
#
#   daal/staging/        relay packs, people's files and the backup handed
#                        to the share sheet (staging moved into the state
#                        directory on 2026-11-20; it was in the cache before)
#   daal/fieldprobe-out/ the sealed network-test report, written there by
#                        the engine and removed by it (specs/field-probe-v2.md)
#
# Nothing else under filesDir is shareable: the database, the keys and the
# engine's store stay out of reach of every other app. Rewritten whole on
# every run, so it is idempotent.
FILE_PATHS="${FILE_PATHS:-$(dirname "$MANIFEST")/res/xml/file_paths.xml}"
mkdir -p "$(dirname "$FILE_PATHS")"
paths_want='<?xml version="1.0" encoding="utf-8"?>
<!-- Written by tools/patch-android-manifest.sh: edit it there. -->
<paths xmlns:android="http://schemas.android.com/apk/res/android">
  <external-path name="my_images" path="." />
  <cache-path name="my_cache_images" path="." />
  <files-path name="daal_staging" path="daal/staging/" />
  <files-path name="daal_fieldprobe" path="daal/fieldprobe-out/" />
</paths>'
if [ ! -f "$FILE_PATHS" ] || [ "$(cat "$FILE_PATHS")" != "$paths_want" ]; then
  printf '%s\n' "$paths_want" > "$FILE_PATHS"
  echo "patched: $FILE_PATHS"
else
  echo "already current: $FILE_PATHS"
fi
grep -qF 'daal/fieldprobe-out/' "$FILE_PATHS" || { echo "FATAL: fieldprobe path missing after patch" >&2; exit 1; }

# Android's own backup is OFF (ANDROID-BACKUP, specs/android-client-v1.md).
#
# Android's default is on. Then the system may copy the app's files folder
# into the person's Google backup, and into a new phone during a
# phone-to-phone transfer: on a family phone the route database and the
# key file beside it, on a publisher's phone the relay records and the keys
# that manage every relay. Those keys leave the phone only through Daal's
# own sealed backup.
#
# Three attributes on <application>, because each covers a different case:
#   allowBackup="false"        cloud backup and adb backup, every version
#   fullBackupContent          the rules Android 11 and older read; they
#                              exclude everything, in case a maker's backup
#                              tool ignores allowBackup
#   dataExtractionRules        Android 12 and later. There allowBackup does
#                              NOT stop a phone-to-phone transfer; only
#                              these rules do. They exclude everything from
#                              both the cloud backup and the transfer.
# The plugin manifest (client-shell/tauri/plugins/daal-platform/android/
# src/main/AndroidManifest.xml) also sets allowBackup="false", so the value
# holds even if this script was not run. tools/release/build-apk.sh checks
# the finished APK.
RES_XML="$(dirname "$FILE_PATHS")"
BACKUP_RULES="$RES_XML/daal_backup_rules.xml"
EXTRACTION_RULES="$RES_XML/daal_data_extraction_rules.xml"
backup_out="$(python3 - "$MANIFEST" <<'PY'
import re, sys
path = sys.argv[1]
src = open(path, encoding='utf-8').read()
m = re.search(r'<application\b[^>]*>', src, re.S)
if not m:
    sys.stderr.write('FATAL: no <application> tag in %s\n' % path)
    sys.exit(1)
tag = m.group(0)
want = [
    ('android:allowBackup', 'false'),
    ('android:fullBackupContent', '@xml/daal_backup_rules'),
    ('android:dataExtractionRules', '@xml/daal_data_extraction_rules'),
]
new_tag = tag
for name, value in want:
    pat = re.compile(re.escape(name) + r'\s*=\s*"[^"]*"')
    if pat.search(new_tag):
        new_tag = pat.sub('%s="%s"' % (name, value), new_tag, count=1)
    else:
        new_tag = new_tag.replace('<application', '<application\n        %s="%s"' % (name, value), 1)
if new_tag != tag:
    src = src[:m.start()] + new_tag + src[m.end():]
    open(path, 'w', encoding='utf-8').write(src)
    print('changed')
PY
)" || exit 1
[ "$backup_out" = "changed" ] && echo "patched: backup off in $MANIFEST"

# Every domain Android knows, for both lists. path="." is the whole domain.
backup_excludes='    <exclude domain="root" path="." />
    <exclude domain="file" path="." />
    <exclude domain="database" path="." />
    <exclude domain="sharedpref" path="." />
    <exclude domain="external" path="." />
    <exclude domain="device_root" path="." />
    <exclude domain="device_file" path="." />
    <exclude domain="device_database" path="." />
    <exclude domain="device_sharedpref" path="." />'
backup_want="<?xml version=\"1.0\" encoding=\"utf-8\"?>
<!-- Written by tools/patch-android-manifest.sh: edit it there.
     Android 11 and older: nothing of Daal's is backed up. -->
<full-backup-content>
$backup_excludes
</full-backup-content>"
extraction_want="<?xml version=\"1.0\" encoding=\"utf-8\"?>
<!-- Written by tools/patch-android-manifest.sh: edit it there.
     Android 12 and later: nothing of Daal's goes to a cloud backup or to
     a new phone in a phone-to-phone transfer. -->
<data-extraction-rules>
  <cloud-backup>
$(printf '%s\n' "$backup_excludes" | sed 's/^/  /')
  </cloud-backup>
  <device-transfer>
$(printf '%s\n' "$backup_excludes" | sed 's/^/  /')
  </device-transfer>
</data-extraction-rules>"
write_if_changed() { # <file> <content>
  if [ ! -f "$1" ] || [ "$(cat "$1")" != "$2" ]; then
    printf '%s\n' "$2" > "$1"
    echo "patched: $1"
  else
    echo "already current: $1"
  fi
}
write_if_changed "$BACKUP_RULES" "$backup_want"
write_if_changed "$EXTRACTION_RULES" "$extraction_want"

# Prove the postcondition rather than trusting the edit.
for needle in 'android.permission.CAMERA' 'android.hardware.camera' \
  'android:name="android.permission.WRITE_EXTERNAL_STORAGE" android:maxSdkVersion="28"' \
  'daal:open-with BEGIN' 'android:name="org.daal.desktop.platform.OpenFileActivity"' 'android.intent.action.SEND' 'android:mimeType="application/octet-stream"' \
  'android:launchMode="singleTask"' \
  '|density|fontScale|layoutDirection|navigation|touchscreen|colorMode|mcc|mnc|fontWeightAdjustment|grammaticalGender"' \
  'android:allowBackup="false"' \
  'android:fullBackupContent="@xml/daal_backup_rules"' \
  'android:dataExtractionRules="@xml/daal_data_extraction_rules"'; do
  grep -qF "$needle" "$MANIFEST" || { echo "FATAL: $needle missing after patch" >&2; exit 1; }
done
# MainActivity itself takes no file: only the launcher starts it.
python3 - "$MANIFEST" <<'PY' || exit 1
import re, sys
src = open(sys.argv[1], encoding='utf-8').read()
m = re.search(r'<activity\b[^>]*android:name="\.MainActivity"[^>]*>.*?</activity>', src, re.S)
if not m or 'intent.action.VIEW' in m.group(0) or 'intent.action.SEND' in m.group(0):
    sys.exit('FATAL: .MainActivity has a VIEW or SEND filter; it belongs on OpenFileActivity')
PY
# Absent, not present: the text share target (decision 3, UX-15), and any
# second allowBackup that says true.
if grep -qF 'android:mimeType="text/plain"' "$MANIFEST"; then
  echo "FATAL: a text/plain filter is in $MANIFEST; Daal must not be in every text share menu (UX-15)" >&2
  exit 1
fi
if grep -qE 'android:allowBackup="true"' "$MANIFEST"; then
  echo "FATAL: android:allowBackup=\"true\" is in $MANIFEST" >&2
  exit 1
fi
for f in "$BACKUP_RULES" "$EXTRACTION_RULES"; do
  [ "$(grep -c 'path="\."' "$f")" -ge 9 ] || { echo "FATAL: $f does not exclude every domain" >&2; exit 1; }
done
