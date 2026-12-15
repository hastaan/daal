#!/usr/bin/env bash
# tools/patch-android-signing.sh — inserts a release signingConfig block
# into the Tauri-generated client-shell/tauri/src-tauri/gen/android/app/build.gradle.kts.
#
# Tauri's `tauri android init` does not configure a release-signing
# key store. This script patches the freshly generated file so the
# release build signs with the key store it is given, and with nothing
# else.
#
# Where the key store comes from, first match wins:
#   1. the environment: DAAL_ANDROID_KEYSTORE (path),
#      DAAL_ANDROID_KEYSTORE_PASSWORD, DAAL_ANDROID_KEY_ALIAS and, if the
#      key has its own password, DAAL_ANDROID_KEY_PASSWORD.
#      tools/release/build-apk.sh sets these, so the path and the password
#      are never written into the tree.
#   2. gen/android/keystore.properties (git-ignored; keyAlias, password,
#      storeFile, optional keyPassword), the older way, kept for CI.
#
# With neither, the release build is left UNSIGNED. Until 2026-12-05 it
# fell back to the Android debug key and still said "release". An APK
# signed with the wrong key cannot be installed over the publisher's
# Daal; the only way past that is to uninstall, which destroys the relay
# records and the keys that manage every relay. An unsigned file cannot
# be installed at all, so the mistake is seen at once.
#
# Idempotent: running it twice is a no-op. A file patched by the older
# version of this script (marker DAAL_RELEASE_SIGNING without _V2) is
# upgraded in place.

set -euo pipefail

ROOT="${ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
APP_GRADLE="${APP_GRADLE:-$ROOT/client-shell/tauri/src-tauri/gen/android/app/build.gradle.kts}"

if [ ! -f "$APP_GRADLE" ]; then
  echo "FATAL: $APP_GRADLE not found (run \`tauri android init\` first)" >&2
  exit 1
fi

python3 - "$APP_GRADLE" <<'PY'
import re, sys, pathlib
p = pathlib.Path(sys.argv[1])
src = p.read_text()
orig = src

def die(msg):
    sys.stderr.write('FATAL: %s (%s)\n' % (msg, p))
    sys.exit(1)

added = []
if "java.io.FileInputStream" not in src:
    added.append("import java.io.FileInputStream")
if "java.util.Properties" not in src:
    added.append("import java.util.Properties")
if added:
    src = "\n".join(added) + "\n" + src

PROPS_DECL = '''
    // DAAL_RELEASE_SIGNING_V2 — wired by tools/patch-android-signing.sh.
    // The key store comes from the environment (tools/release/build-apk.sh
    // sets it, so no path or password is written into the tree) or else
    // from keystore.properties (git-ignored, the older way, for CI).
    // With neither, the release build is left UNSIGNED. It never falls
    // back to the debug key: an APK signed with the wrong key forces an
    // uninstall on the publisher's phone, and that destroys the relay keys.
    val keystorePropertiesFile = rootProject.file("keystore.properties")
    val keystoreProperties = Properties()
    if (keystorePropertiesFile.exists()) {
        FileInputStream(keystorePropertiesFile).use { keystoreProperties.load(it) }
    }
    fun daalSigning(env: String, prop: String): String? =
        System.getenv(env)?.takeIf { it.isNotEmpty() }
            ?: (keystoreProperties[prop] as String?)?.takeIf { it.isNotEmpty() }
    val releaseStoreFile = daalSigning("DAAL_ANDROID_KEYSTORE", "storeFile")
    val releaseStorePassword = daalSigning("DAAL_ANDROID_KEYSTORE_PASSWORD", "password")
    val releaseKeyAlias = daalSigning("DAAL_ANDROID_KEY_ALIAS", "keyAlias")
    val releaseKeyPassword = daalSigning("DAAL_ANDROID_KEY_PASSWORD", "keyPassword") ?: releaseStorePassword
    val hasReleaseKeystore = releaseStoreFile != null && releaseStorePassword != null && releaseKeyAlias != null
'''

CREATE_RELEASE = '''        if (hasReleaseKeystore) {
            create("release") {
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
                storeFile = file(releaseStoreFile!!)
                storePassword = releaseStorePassword
            }
        }
'''

SIGN_LINE = '            if (hasReleaseKeystore) { signingConfig = signingConfigs.getByName("release") }\n'

# The pieces the first version of this script wrote, verbatim, so an
# already patched file can be upgraded without running `tauri android init`.
OLD_PROPS_DECL = '''
    // DAAL_RELEASE_SIGNING — wired by tools/patch-android-signing.sh.
    // CI writes keystore.properties before invoking `tauri android build`.
    // Local dev without secrets falls back to the debug signing config
    // (release builds remain installable for engineers).
    val keystorePropertiesFile = rootProject.file("keystore.properties")
    val keystoreProperties = Properties()
    val hasReleaseKeystore = keystorePropertiesFile.exists()
    if (hasReleaseKeystore) {
        keystoreProperties.load(FileInputStream(keystorePropertiesFile))
    }
'''
OLD_CREATE_RELEASE = '''        if (hasReleaseKeystore) {
            create("release") {
                keyAlias = keystoreProperties["keyAlias"] as String
                keyPassword = keystoreProperties["password"] as String
                storeFile = file(keystoreProperties["storeFile"] as String)
                storePassword = keystoreProperties["password"] as String
            }
        }
'''
OLD_SIGN_LINE = '            signingConfig = if (hasReleaseKeystore) signingConfigs.getByName("release") else signingConfigs.getByName("debug")\n'

if 'DAAL_RELEASE_SIGNING_V2' in src:
    pass
elif 'DAAL_RELEASE_SIGNING' in src:
    for old, new in ((OLD_PROPS_DECL, PROPS_DECL), (OLD_CREATE_RELEASE, CREATE_RELEASE), (OLD_SIGN_LINE, SIGN_LINE)):
        if src.count(old) != 1:
            die('an older signing patch is in the file but not in the form this script knows; '
                'run `tauri android init` again (or remove gen/android) and re-run')
        src = src.replace(old, new)
else:
    # 1. The key store declarations at the top of the android { } block.
    src, n = re.subn(r'(android\s*\{\s*\n)', lambda m: m.group(1) + PROPS_DECL + '\n', src, count=1)
    if n != 1:
        die('no android { block')
    # 2. Merge create("release") into an existing signingConfigs { }, or add one.
    if re.search(r'signingConfigs\s*\{', src):
        src = re.sub(r'(signingConfigs\s*\{\s*\n)', lambda m: m.group(1) + CREATE_RELEASE, src, count=1)
    else:
        anchor = 'val hasReleaseKeystore = releaseStoreFile != null && releaseStorePassword != null && releaseKeyAlias != null\n'
        src = src.replace(anchor, anchor + '    signingConfigs {\n' + CREATE_RELEASE + '    }\n', 1)
    # 3. The release buildType signs with it when there is one.
    src, n = re.subn(r'(getByName\("release"\)\s*\{\s*\n)', lambda m: m.group(1) + SIGN_LINE, src, count=1)
    if n != 1:
        die('no release buildType')

# 4. APK size reduction patches.
#    - isShrinkResources = true: removes unused drawables, layouts, etc.
#    - packaging block: drop Kotlin metadata that is already stripped.
#    The desktop engine Tauri copies into assets is kept out by step 5.
SIZE_PATCH = '''            isShrinkResources = true
            packaging {
                resources.excludes.add("META-INF/*.kotlin_module")
                resources.excludes.add("kotlin-tooling-metadata.json")
                resources.excludes.add("DebugProbesKt.bin")
                jniLibs.useLegacyPackaging = true
            }
'''
if 'isShrinkResources = true' not in src:
    src = src.replace(SIGN_LINE, SIGN_LINE + SIZE_PATCH, 1)
# A file patched before 2026-12-08 has a line that never worked:
# packaging.resources.excludes filters Java resources, not assets.
OLD_ASSET_EXCLUDE = '''                // Tauri's bundle.resources copies libdaalcore.so into
                // assets/resources/ for every platform. On Android the
                // file is loaded via JNI from lib/<abi>/ instead, so
                // the assets copy is dead weight (~15 MB per APK).
                resources.excludes.add("assets/resources/libdaalcore.so")
'''
src = src.replace(OLD_ASSET_EXCLUDE, '', 1)

# 5. Keep Tauri's bundle.resources out of the APK. Tauri copies them
#    into assets/resources/ for every platform: the desktop engine
#    libdaalcore.so for Linux x86-64 (about 12 MB packed, a file no phone
#    can load) and a README for developers. On Android the engine is
#    loaded from lib/<abi>/. The family gets the APK as a chat
#    attachment on a slow line, so every MB counts.
#    ignoreAssetsPatterns replaces Android's default list, so that list
#    is repeated here.
ASSETS_PATCH = '''
    // DAAL_NO_DESKTOP_ASSETS: wired by tools/patch-android-signing.sh.
    // Tauri copies bundle.resources (the desktop engine for Linux, about
    // 12 MB packed, and a README) into assets/resources/; no phone can
    // load that engine, it uses lib/<abi>/. Kept out of the APK here.
    // The first entries are Android's default ignore list.
    androidResources {
        ignoreAssetsPatterns.addAll(listOf(
            "!.svn", "!.git", "!.ds_store", "!*.scc", ".*", "<dir>_*",
            "!CVS", "!thumbs.db", "!picasa.ini", "!*~",
            "<dir>resources",
        ))
    }
'''
if 'DAAL_NO_DESKTOP_ASSETS' not in src:
    src, n = re.subn(r'(android\s*\{\s*\n)', lambda m: m.group(1) + ASSETS_PATCH, src, count=1)
    if n != 1:
        die('no android { block')

# 6. Native symbols: kept in debug builds only. Tauri's template puts
#    `packaging { jniLibs.keepDebugSymbols.add(...) }` inside
#    getByName("debug"), but a build type has no packaging block of its
#    own: it resolves to android.packaging and keeps every library
#    unstripped in RELEASE too. That block is removed here; debug keeps
#    its symbols through the variant API instead.
#    In release AGP strips the app library (cargo already strips it,
#    src-tauri/Cargo.toml; this is the second line of defence). The
#    engine, the publisher helper and libcronet.so are packaged byte for
#    byte as built and checked (tools/build-*-android.sh, the .so
#    manifests): they are stripped where they are built.
TAURI_KEEP_SYMBOLS = re.compile(
    r'[ \t]*packaging \{\s*(?:jniLibs\.keepDebugSymbols\.add\("\*/[^"/]+/\*\.so"\)\s*)+\}[ \t]*\n?')
JNI_PATCH = '''
    // DAAL_RELEASE_JNI_STRIP: wired by tools/patch-android-signing.sh.
    // Release builds strip the app library; these three are packaged
    // exactly as tools/build-*-android.sh built and checked them.
    packaging {
        jniLibs.keepDebugSymbols.add("**/libdaalcore.so")
        jniLibs.keepDebugSymbols.add("**/libdaal_deploy.so")
        jniLibs.keepDebugSymbols.add("**/libcronet.so")
    }
'''
JNI_VARIANTS = '''
// DAAL_RELEASE_JNI_STRIP: debug builds keep every native symbol (for
// ndk-stack); release builds do not (tools/patch-android-signing.sh).
androidComponents {
    onVariants(selector().withBuildType("debug")) { variant ->
        variant.packaging.jniLibs.keepDebugSymbols.add("**/*.so")
    }
}
'''
if 'DAAL_RELEASE_JNI_STRIP' not in src:
    src = TAURI_KEEP_SYMBOLS.sub('', src)
    src, n = re.subn(r'(android\s*\{\s*\n)', lambda m: m.group(1) + JNI_PATCH, src, count=1)
    if n != 1:
        die('no android { block')
    src = src.rstrip('\n') + '\n' + JNI_VARIANTS

# 7. Only the languages the app speaks: English and Persian. The resource
#    table otherwise carries about 115 locales of appcompat and Material
#    strings (360 KB of every APK, stored uncompressed). A phone set to a
#    third language sees those few system strings (dialog buttons) in
#    English; the app itself is English and Persian only. RTL resources
#    and the plugin's values-fa are kept.
LOCALE_PATCH = '''
    // DAAL_LOCALE_FILTER: wired by tools/patch-android-signing.sh.
    // Only the app's two languages go into the resource table.
    androidResources {
        localeFilters += listOf("en", "fa")
    }
'''
if 'DAAL_LOCALE_FILTER' not in src:
    src, n = re.subn(r'(android\s*\{\s*\n)', lambda m: m.group(1) + LOCALE_PATCH, src, count=1)
    if n != 1:
        die('no android { block')

# Postconditions: the patch is whole, and nothing signs a release with the
# debug key.
for needle in ('DAAL_RELEASE_SIGNING_V2', SIGN_LINE, 'create("release")', 'isShrinkResources = true',
               'DAAL_NO_DESKTOP_ASSETS', '"<dir>resources"',
               'DAAL_RELEASE_JNI_STRIP', 'withBuildType("debug")', 'DAAL_LOCALE_FILTER',
               'localeFilters += listOf("en", "fa")'):
    if needle not in src:
        die('after the patch, missing: %s' % needle.strip())
if re.search(r'getByName\("release"\)\s*\{[^}]*signingConfigs\.getByName\("debug"\)', src, re.S) \
        or 'else signingConfigs.getByName("debug")' in src:
    die('the release build still names the debug signing config')
if TAURI_KEEP_SYMBOLS.search(src) or re.search(r'(?<!variant\.packaging\.)jniLibs\.keepDebugSymbols\.add\("\*/[^"/]+/\*\.so"\)', src):
    die('a keepDebugSymbols for every library is still in the android block: release builds would ship them unstripped')

if src != orig:
    p.write_text(src)
    print("patched", p)
else:
    print("patch already applied")
PY

echo "==> done"
