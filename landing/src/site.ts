// Addresses. Every page exists in Persian and English with the same
// slug: /daal/fa/iran/ and /daal/en/iran/. /daal/ is a copy of the
// Persian home. Links are built from the base (import.meta.env.BASE_URL,
// '/daal/' on GitHub Pages), never written by hand, so they also hold on
// the 404 page, which GitHub serves at any missing address.

import type { Lang } from './lang';

export type Slug =
  | ''
  | 'iran'
  | 'abroad'
  | 'install/android'
  | 'install/windows'
  | 'install/linux'
  | 'verify'
  | 'linux-cli';

export const SLUGS: Slug[] = ['', 'iran', 'abroad', 'install/android', 'install/windows', 'install/linux', 'verify', 'linux-cli'];

export const BASE: string = import.meta.env.BASE_URL;

/** Root-absolute address of a page, e.g. /daal/fa/iran/. */
export function href(lang: Lang, slug: Slug, hash = ''): string {
  return `${BASE}${lang}/${slug ? `${slug}/` : ''}${hash ? `#${hash}` : ''}`;
}

/** Root-absolute address of a file at the site's root (favicons, licence). */
export function asset(path: string): string {
  return `${BASE}${path.replace(/^\//, '')}`;
}
