// landing/src/downloads.ts: what the page offers for download.
//
// The list is src/published.json, and only that. It names a release tag
// and, for each file, its size, SHA-256 and build date. It is edited by
// hand after a file is published, and landing/check-downloads.mjs checks
// it (tools/deploy-landing.sh runs that check, against the real release,
// before the page is published). Today it is empty, so the page offers
// no download: see PUB-DL in docs/backlog-finish.md.
//
// The repository comes from one setting (tools/release/repo.sh), passed
// in by vite.config.ts as __RELEASE_REPO__. Nothing is fetched at run
// time: the page must work where the GitHub API is blocked.

import published from './published.json';

declare const __RELEASE_REPO__: string;

export interface DownloadFile {
  /** Which platform the file is for. Only "android" passes the check today. */
  platform: string;
  /** File name as it appears on the release page. */
  name: string;
  /** What it is, in a few words, e.g. "Android phones". */
  label: string;
  /** Size in bytes. */
  bytes: number;
  /** SHA-256 of the file, lowercase hex. */
  sha256: string;
  /** Build date, YYYY-MM-DD. */
  built: string;
}

export interface Catalog {
  tag: string;
  files: DownloadFile[];
}

export const CATALOG: Catalog = published as Catalog;
export const REPO_URL = `https://github.com/${__RELEASE_REPO__}`;
export const RELEASE_PAGE_URL = CATALOG.tag ? `${REPO_URL}/releases/tag/${CATALOG.tag}` : '';

export function downloadUrl(file: DownloadFile): string {
  return `${REPO_URL}/releases/download/${CATALOG.tag}/${file.name}`;
}

/** "41.2 MB" from a byte count. */
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '';
  const kb = n / 1024;
  if (kb < 1024) return `${Math.round(kb)} KB`;
  const mb = kb / 1024;
  return mb >= 10 ? `${mb.toFixed(1)} MB` : `${mb.toFixed(2)} MB`;
}
