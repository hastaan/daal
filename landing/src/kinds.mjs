// landing/src/kinds.mjs: the kinds of file the page can offer, in one
// place. landing/check-downloads.mjs checks the catalog against it and the
// page decides from it which file is the main button of each card.
//
// File names may still change (desktop packaging spec §5.16): change them
// here only, and the checker, its tests and the page follow.
//
// `version` is the release tag without its leading "v" (v0.3.0 → 0.3.0).

/** Escapes a string for use inside a RegExp. */
function esc(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * Each kind: the platform it belongs to, whether it is the card's main
 * file, and the only file name it may have for a given version.
 * APK names carry the short commit id (tools/release/build-apk.sh
 * apk_file_name). A "-test" or "-ft" build, or a "-dirty" commit id, does
 * not match: those files are never for people.
 */
export const KINDS = {
  'apk-arm64': {
    platform: 'android',
    main: true,
    name: (v) => new RegExp(`^daal-${esc(v)}-[0-9a-f]{7,40}-arm64\\.apk$`),
    example: (v) => `daal-${v}-abc1234-arm64.apk`,
  },
  'apk-arm32': {
    platform: 'android',
    main: false,
    name: (v) => new RegExp(`^daal-${esc(v)}-[0-9a-f]{7,40}-arm32\\.apk$`),
    example: (v) => `daal-${v}-abc1234-arm32.apk`,
  },
  'win-full': {
    platform: 'windows',
    main: true,
    name: (v) => new RegExp(`^Daal_${esc(v)}_x64-setup-full\\.exe$`),
    example: (v) => `Daal_${v}_x64-setup-full.exe`,
  },
  'win-small': {
    platform: 'windows',
    main: false,
    name: (v) => new RegExp(`^Daal_${esc(v)}_x64-setup\\.exe$`),
    example: (v) => `Daal_${v}_x64-setup.exe`,
  },
  deb: {
    platform: 'linux',
    main: true,
    name: (v) => new RegExp(`^Daal_${esc(v)}_amd64\\.deb$`),
    example: (v) => `Daal_${v}_amd64.deb`,
  },
  rpm: {
    platform: 'linux',
    main: false,
    name: (v) => new RegExp(`^Daal-${esc(v)}-1\\.x86_64\\.rpm$`),
    example: (v) => `Daal-${v}-1.x86_64.rpm`,
  },
  appimage: {
    platform: 'linux',
    main: false,
    name: (v) => new RegExp(`^Daal_${esc(v)}_amd64\\.AppImage$`),
    example: (v) => `Daal_${v}_amd64.AppImage`,
  },
};

/** Card order on the page. */
export const PLATFORM_ORDER = ['android', 'windows', 'linux'];

/** The kinds of one platform, main file first. */
export function kindsOf(platform) {
  return Object.keys(KINDS)
    .filter((k) => KINDS[k].platform === platform)
    .sort((a, b) => Number(KINDS[b].main) - Number(KINDS[a].main));
}

/**
 * The date a connect through a relay on Windows was walked and recorded
 * (desktop packaging spec S3 / M5 item 2, desktop proxy mode §8 Q3).
 * Empty means: Windows files are refused and the Windows install page
 * says "Not ready yet". Set it, with the record's place in the comment,
 * only after that walk passed.
 *
 * Recorded 2026-12-17: docs/desktop-m5-results.md (branch
 * feat/desktop-packaging), "Windows 11 VM", item 2: a `.sbp` by
 * double-click, words matched, connected on VLESS Reality and on Naive,
 * egress = relay IP; item 2 (`.sbpx`) passed on 61f53ac the same way,
 * with the system proxy set and restored.
 */
export const WINDOWS_CONNECT_WALKED = '2026-12-17';

/** Whether Windows files may be offered. */
export function windowsReady() {
  return WINDOWS_CONNECT_WALKED !== '';
}

/**
 * The date the packaged Linux files (the deb, and the AppImage if it is
 * offered) were walked through a relay and recorded (desktop packaging
 * spec M2.3 accept run and the M5 Linux items). The GNOME walk of a
 * development build does not count: the packages are what people get.
 * Empty until then: Linux files are refused and the page offers none.
 * Set it, with the record's place in the comment, only after that walk
 * passed.
 *
 * Recorded 2026-12-28: docs/desktop-m5-results.md, "M8 build bc39418
 * through a relay": the deb (window and `daal run`) and the AppImage,
 * egress = relay IP, system proxy set and put back.
 */
export const LINUX_PACKAGE_WALKED = '2026-12-28';

/** Whether Linux files may be offered. */
export function linuxReady() {
  return LINUX_PACKAGE_WALKED !== '';
}

/** Desktop kinds: their names carry no commit, so the catalog names it. */
export const DESKTOP_KINDS = Object.keys(KINDS).filter((k) => KINDS[k].platform !== 'android');
