#!/usr/bin/env node
// landing/check-downloads.mjs: the landing page offers only files that
// work and that exist (PUB-DL).
//
//   node landing/check-downloads.mjs                      # checks src/published.json
//   node landing/check-downloads.mjs --published FILE     # and that each file is in the release
//
// FILE is what `gh release view TAG --json tagName,isDraft,assets` prints
// for the catalog's tag. tools/deploy-landing.sh makes it and refuses to
// publish the page when this check fails.
//
// The rules, and why:
//   * Only Android files. Android is the only platform that carries
//     traffic (docs/platform-reality.md); the desktop and iOS apps cannot
//     connect, so offering them offers nothing that works.
//   * Never a desktop file built before 2026-08-18. Those builds could
//     say "Connected" while traffic went out in the clear. This rule
//     stays even if desktop is ever allowed again.
//   * Every file names its size and SHA-256, so the page can show what a
//     person should get.
//   * With --published: the release exists, is not a draft, and holds
//     every listed file with the listed size. A link to a release that
//     does not exist sends people to a GitHub error page.
// An empty catalog is valid: the page then offers no download.

import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const WORKING_PLATFORMS = ['android'];
export const DESKTOP_PLATFORMS = ['linux', 'windows', 'macos'];
export const DESKTOP_FIX_DATE = '2026-08-18';

/** Returns a list of problems; empty means the catalog may be published. */
export function checkCatalog(catalog, published) {
  const problems = [];
  if (typeof catalog !== 'object' || catalog === null) return ['the catalog is not an object'];
  const { tag, files } = catalog;
  if (!Array.isArray(files)) return ['"files" is not a list'];
  if (typeof tag !== 'string') problems.push('"tag" is not a string');
  if (files.length === 0) {
    if (tag) problems.push('"tag" is set but no file is listed');
    return problems;
  }
  if (!/^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$/.test(tag)) problems.push(`"tag" ${JSON.stringify(tag)} is not like v0.3.0`);
  const seen = new Set();
  for (const f of files) {
    const name = f && typeof f.name === 'string' ? f.name : '';
    const where = name || JSON.stringify(f);
    if (!/^[A-Za-z0-9._+-]+$/.test(name)) problems.push(`${where}: "name" must be a plain file name`);
    if (seen.has(name)) problems.push(`${where}: listed twice`);
    seen.add(name);
    if (typeof f.label !== 'string' || !f.label) problems.push(`${where}: "label" is missing`);
    if (!Number.isInteger(f.bytes) || f.bytes <= 0) problems.push(`${where}: "bytes" must be the file size`);
    if (!/^[0-9a-f]{64}$/.test(f.sha256 ?? '')) problems.push(`${where}: "sha256" must be 64 lowercase hex characters`);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(f.built ?? '')) problems.push(`${where}: "built" must be the build date, YYYY-MM-DD`);
    if (DESKTOP_PLATFORMS.includes(f.platform) && !(f.built >= DESKTOP_FIX_DATE)) {
      problems.push(`${where}: a desktop build from before ${DESKTOP_FIX_DATE} can say Connected while traffic goes out in the clear`);
    }
    if (!WORKING_PLATFORMS.includes(f.platform)) {
      problems.push(`${where}: platform ${JSON.stringify(f.platform)} carries no traffic today (docs/platform-reality.md)`);
    }
  }
  if (published !== undefined) {
    if (!published || published.tagName !== tag) {
      problems.push(`release ${tag} was not found`);
    } else {
      if (published.isDraft) problems.push(`release ${tag} is a draft, so its files cannot be downloaded`);
      const assets = new Map((published.assets ?? []).map((a) => [a.name, a.size]));
      for (const f of files) {
        if (!assets.has(f.name)) problems.push(`${f.name} is not in release ${tag}`);
        else if (assets.get(f.name) !== f.bytes) problems.push(`${f.name}: ${assets.get(f.name)} bytes published, ${f.bytes} listed`);
      }
    }
  }
  return problems;
}

function main(argv) {
  const here = dirname(fileURLToPath(import.meta.url));
  const catalog = JSON.parse(readFileSync(join(here, 'src', 'published.json'), 'utf8'));
  let published;
  const i = argv.indexOf('--published');
  if (i >= 0) {
    const raw = readFileSync(argv[i + 1], 'utf8').trim();
    published = raw ? JSON.parse(raw) : null;
  }
  const problems = checkCatalog(catalog, published);
  if (problems.length) {
    for (const p of problems) console.error(`check-downloads: ${p}`);
    process.exit(1);
  }
  console.log(catalog.files.length ? `check-downloads: ${catalog.files.length} file(s) of ${catalog.tag} may be offered` : 'check-downloads: no file is offered');
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) main(process.argv.slice(2));
