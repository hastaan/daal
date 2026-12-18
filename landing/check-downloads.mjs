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
//   * Android files; Windows files only once a connect through a relay
//     on Windows is recorded (WINDOWS_CONNECT_WALKED in src/kinds.mjs,
//     recorded 2026-12-17);
//     Linux files only once the packaged files are walked through a
//     relay (LINUX_PACKAGE_WALKED, same file). Desktop proxy mode merged on 2026-12-16 (#55,
//     specs/desktop-proxy-mode-v1.md): Linux and Windows carry traffic
//     through the system proxy. macOS and iOS still have no data plane
//     (docs/platform-reality.md), so offering them offers nothing that
//     works.
//   * Never a desktop file built before 2026-08-18. Those builds could
//     say "Connected" while traffic went out in the clear. This rule
//     stays.
//   * Never a desktop file built before 2026-12-16: desktop builds from
//     before proxy mode connect nothing.
//   * Every file has a kind (src/kinds.mjs) that fixes its platform and
//     its exact name for the tag's version. A desktop file cannot pass as
//     Android, a file of another version cannot slip into the list, and
//     the page's advice (which file is the main button) follows the kind.
//   * No field-test ("-ft") or candidate-word ("-test") APK: field-test
//     builds carry report sending, candidate-word builds are not for
//     people. Desktop file names carry no commit, so each desktop file
//     names the commit it was built from ("commit"), never a dirty one.
//   * One file per kind: one main button per card.
//   * Never the preview catalog ("fixture": true): its hashes and sizes
//     are made up.
//   * Every file names its size and SHA-256, so the page can show what a
//     person should get.
//   * With --published: the release exists, is not a draft, and holds
//     every listed file with the listed size. A link to a release that
//     does not exist sends people to a GitHub error page.
// An empty catalog is valid: the page then offers no download.

import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { DESKTOP_KINDS, KINDS, linuxReady, windowsReady } from './src/kinds.mjs';

/** The platforms whose files may be offered today. */
export function workingPlatforms({ windows = windowsReady(), linux = linuxReady() } = {}) {
  return ['android', ...(windows ? ['windows'] : []), ...(linux ? ['linux'] : [])];
}
export const WORKING_PLATFORMS = workingPlatforms();
export const DESKTOP_PLATFORMS = ['linux', 'windows', 'macos'];
export const DESKTOP_FIX_DATE = '2026-08-18';
export const DESKTOP_PROXY_DATE = '2026-12-16';

/**
 * Returns a list of problems; empty means the catalog may be published.
 * `options.windows` and `options.linux` override windowsReady() and
 * linuxReady() (for the tests only).
 */
export function checkCatalog(catalog, published, options = {}) {
  const working = workingPlatforms({ windows: options.windows ?? windowsReady(), linux: options.linux ?? linuxReady() });
  const problems = [];
  if (typeof catalog !== 'object' || catalog === null) return ['the catalog is not an object'];
  if (catalog.fixture) problems.push('this is the preview catalog ("fixture"): its files are not real');
  const { tag, files } = catalog;
  if (!Array.isArray(files)) return [...problems, '"files" is not a list'];
  if (typeof tag !== 'string') problems.push('"tag" is not a string');
  if (files.length === 0) {
    if (tag) problems.push('"tag" is set but no file is listed');
    return problems;
  }
  const tagOk = /^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$/.test(tag);
  if (!tagOk) problems.push(`"tag" ${JSON.stringify(tag)} is not like v0.3.0`);
  const version = tagOk ? tag.slice(1) : '';
  const seen = new Set();
  const kinds = new Set();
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
    } else if (DESKTOP_PLATFORMS.includes(f.platform) && !(f.built >= DESKTOP_PROXY_DATE)) {
      problems.push(`${where}: a desktop build from before proxy mode (${DESKTOP_PROXY_DATE}) connects nothing`);
    }
    if (!working.includes(f.platform)) {
      if (f.platform === 'windows') {
        problems.push(`${where}: no connect through a relay on Windows is recorded yet (WINDOWS_CONNECT_WALKED in landing/src/kinds.mjs)`);
      } else if (f.platform === 'linux') {
        problems.push(`${where}: the Linux packages are not walked through a relay yet (LINUX_PACKAGE_WALKED in landing/src/kinds.mjs)`);
      } else {
        problems.push(`${where}: platform ${JSON.stringify(f.platform)} carries no traffic today (docs/platform-reality.md)`);
      }
    }
    if (/-(ft|test)(-|\.)/.test(name) || /-dirty-/.test(name)) {
      problems.push(`${where}: a field-test, candidate-word or dirty build is never for people`);
    }
    if (DESKTOP_KINDS.includes(f.kind) || DESKTOP_PLATFORMS.includes(f.platform)) {
      if (typeof f.commit !== 'string' || !/^[0-9a-f]{7,40}$/.test(f.commit)) {
        problems.push(`${where}: "commit" must be the commit it was built from (7 to 40 hex characters, never a dirty tree)`);
      }
    }
    const kind = KINDS[f.kind];
    if (!Object.hasOwn(KINDS, f.kind ?? '')) {
      problems.push(`${where}: "kind" must be one of ${Object.keys(KINDS).join(', ')}`);
    } else {
      if (kind.platform !== f.platform) problems.push(`${where}: kind ${f.kind} is a ${kind.platform} file, not ${f.platform}`);
      if (version && !kind.name(version).test(name)) {
        problems.push(`${where}: a ${f.kind} file of ${tag} is named like ${kind.example(version)}`);
      }
      if (kinds.has(f.kind)) problems.push(`${where}: a second ${f.kind} file; one per kind`);
      kinds.add(f.kind);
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
