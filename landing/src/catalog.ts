// What the page offers for download.
//
// The list is src/published.json, and only that (the preview build reads
// fixtures/catalog.preview.json instead; see vite.config.ts). It names a
// release tag and, for each file, its kind (src/kinds.mjs), size, SHA-256
// and build date. It is edited by hand after a file is published, and
// landing/check-downloads.mjs checks it (tools/deploy-landing.sh runs that
// check against the real release before the page is published). It stays
// empty until the release exists, and the page then offers no download.
//
// The repository comes from one setting (tools/release/repo.sh), passed
// in by vite.config.ts as __RELEASE_REPO__. Nothing is fetched at run
// time: the page must work where the GitHub API is blocked.

import raw from '@catalog';
import { KINDS, PLATFORM_ORDER, kindsOf, linuxReady, windowsReady, type Kind, type Platform } from './kinds.mjs';
import { type Lang } from './lang';
import { formatSize as sizeText } from './size.mjs';

export interface DownloadFile {
  platform: Platform;
  kind: Kind;
  /** File name as it appears on the release page. */
  name: string;
  /** An English note for the release only; the page writes its own labels. */
  label: string;
  bytes: number;
  /** SHA-256 of the file, lowercase hex. */
  sha256: string;
  /** Build date, YYYY-MM-DD. */
  built: string;
  /** Desktop files: the commit they were built from. */
  commit?: string;
}

interface Catalog {
  tag: string;
  files: DownloadFile[];
  fixture?: boolean;
}

export const CATALOG = raw as unknown as Catalog;

/** The preview build: made-up files, a banner on every page. */
export const FIXTURE = CATALOG.fixture === true;

export const REPO_URL = `https://github.com/${__RELEASE_REPO__}`;
export const RELEASE_PAGE_URL = CATALOG.tag ? `${REPO_URL}/releases/tag/${CATALOG.tag}` : '';

/** The version the files are for, or the tree's VERSION when there are none. */
export const VERSION = CATALOG.tag ? CATALOG.tag.replace(/^v/, '') : __TREE_VERSION__;

/**
 * Windows is shown only once a relay connect on Windows is recorded
 * (WINDOWS_CONNECT_WALKED in kinds.mjs). The preview shows it anyway, so
 * the owner can read the Windows text; check-downloads.mjs refuses a real
 * catalog with Windows files until then.
 */
export const WINDOWS_SHOWN = windowsReady() || FIXTURE;

/**
 * Linux files are offered only once the packaged files are walked through
 * a relay (LINUX_PACKAGE_WALKED in kinds.mjs); the install guide is shown
 * anyway and says to get the file from the person helping you.
 */
export const LINUX_FILES_SHOWN = linuxReady() || FIXTURE;

export function downloadUrl(file: DownloadFile): string {
  return `${REPO_URL}/releases/download/${CATALOG.tag}/${file.name}`;
}

/** The files of one platform, main file first; none for a platform not shown. */
export function filesFor(platform: Platform): DownloadFile[] {
  if (platform === 'windows' && !WINDOWS_SHOWN) return [];
  if (platform === 'linux' && !LINUX_FILES_SHOWN) return [];
  const order = kindsOf(platform);
  return CATALOG.files
    .filter((f) => f.platform === platform && KINDS[f.kind]?.platform === platform)
    .sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind));
}

export function shownPlatforms(): Platform[] {
  return PLATFORM_ORDER.filter((p) => filesFor(p).length > 0);
}

export function hasDownloads(): boolean {
  return shownPlatforms().length > 0;
}

/** The catalog's file of this kind, if any. */
export function fileOfKind(kind: Kind): DownloadFile | undefined {
  return CATALOG.files.find((f) => f.kind === kind && filesFor(f.platform).includes(f));
}

/** The file name to show in an example command. */
export function nameOfKind(kind: Kind): string {
  return fileOfKind(kind)?.name ?? KINDS[kind].example(VERSION);
}

/**
 * "29 MB" / «۲۹ مگابایت»: binary megabytes, as Windows and browsers show
 * them (src/size.mjs, tested in check-downloads.test.mjs).
 */
export function formatSize(bytes: number, lang: Lang): string {
  return sizeText(bytes, lang);
}
