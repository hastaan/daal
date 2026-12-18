#!/usr/bin/env node
// landing/check-text.mjs: what the page says (landing/PLAN.md §7).
//
//   node landing/check-text.mjs            # the sources (no build needed)
//   node landing/check-text.mjs dist       # and a built site
//
// Sources: every app label a page quotes exists, in Persian and English,
// in the overlay the app loads; pending desktop labels are not in the app
// yet; the Persian rules, the banned claims and the personal-data patterns
// hold on the page sources. build.mjs runs checkBuilt() on every build:
// the same rules on the finished HTML (titles, meta and the 404 page
// included), plus fa/en parity, lang and dir, no script, no outside asset,
// and the preview banner exactly where it belongs.
//
// A deny-list of names (people, relays) is never written into the
// repository, not even as a list of what to refuse: set
// DAAL_LANDING_DENYLIST to a file outside it, one name per line, and the
// checks refuse those names too.

import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  ALLOWED_IPV4,
  ALLOWED_NEGATIONS,
  BANNED_CLAIMS,
  PERSIAN_BANS,
  PERSONAL_DATA,
  PREVIEW_BANNER,
} from './src/text-rules.mjs';

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = join(HERE, '..');

/** The app's label overlay, exactly as client-ui/src/lib/i18n.ts builds it. */
export function appLabels() {
  const dir = join(ROOT, 'client-ui/src/i18n');
  const load = (f) => JSON.parse(readFileSync(join(dir, f), 'utf8'));
  return {
    en: { ...load('en.json'), ...load('d2/desktop.en.json'), ...load('d2/onboarding.en.json'), ...load('d2/d2-extra.en.json') },
    fa: { ...load('fa.json'), ...load('d2/desktop.fa.json'), ...load('d2/onboarding.fa.json'), ...load('d2/d2-extra.fa.json') },
  };
}

export function pendingLabels() {
  const raw = JSON.parse(readFileSync(join(HERE, 'src/labels-pending.json'), 'utf8'));
  delete raw._note;
  return raw;
}

function denyList() {
  const f = process.env.DAAL_LANDING_DENYLIST;
  if (!f) return [];
  return readFileSync(f, 'utf8')
    .split('\n')
    .map((s) => s.trim())
    .filter((s) => s && !s.startsWith('#'));
}

/** Banned claims in `text`, the allowed negations taken out first. */
export function claimProblems(text) {
  let t = text;
  for (const ok of ALLOWED_NEGATIONS) t = t.split(ok).join(' ');
  return BANNED_CLAIMS.filter((re) => re.test(t)).map((re) => `a banned claim (${re})`);
}

export function persianProblems(text) {
  return PERSIAN_BANS.filter(([re]) => re.test(text)).map(([re, why]) => `${why}: ${JSON.stringify(text.match(re)?.[0])}`);
}

/** Personal data in `text`; `allowedHashes` are the catalog's own SHA-256 values. */
export function personalDataProblems(text, allowedHashes = new Set()) {
  const out = [];
  for (const [re, what] of PERSONAL_DATA) {
    for (const m of text.matchAll(re)) {
      const v = m[0];
      if (what === 'an IPv4 address' && ALLOWED_IPV4.includes(v)) continue;
      if (what === 'a 64-character hash' && allowedHashes.has(v.toLowerCase())) continue;
      out.push(`${what}: ${v}`);
    }
  }
  for (const name of denyList()) if (text.includes(name)) out.push('a name from the deny-list');
  return out;
}

function walk(dir, ext) {
  return readdirSync(dir, { recursive: true })
    .map((f) => join(dir, String(f)))
    .filter((f) => statSync(f).isFile() && ext.some((e) => f.endsWith(e)));
}

/** Checks the page sources (no build needed). */
export function checkSources() {
  const problems = [];
  const app = appLabels();
  const pending = pendingLabels();
  for (const [key, v] of Object.entries(pending)) {
    if (key in app.en || key in app.fa) problems.push(`labels-pending.json: ${key} is in the app now; delete it from the pending list`);
    if (!v?.en?.trim() || !v?.fa?.trim()) problems.push(`labels-pending.json: ${key} needs both en and fa`);
  }
  const sources = walk(join(HERE, 'src'), ['.tsx', '.ts', '.json']).filter(
    (f) => !f.endsWith('text-rules.mjs') && !f.endsWith('published.json') && !f.endsWith('.d.ts'),
  );
  for (const f of sources) {
    const where = relative(HERE, f);
    const text = readFileSync(f, 'utf8');
    for (const m of text.matchAll(/<L k="([^"]+)"/g)) {
      const key = m[1];
      for (const lang of ['en', 'fa']) {
        const v = app[lang][key] ?? pending[key]?.[lang];
        if (typeof v !== 'string' || !v.trim()) problems.push(`${where}: app label ${key} has no ${lang} text`);
      }
    }
    for (const p of persianProblems(text)) problems.push(`${where}: ${p}`);
    for (const p of claimProblems(text)) problems.push(`${where}: ${p}`);
    for (const p of personalDataProblems(text)) problems.push(`${where}: ${p}`);
    if (/dir=["']auto["']/.test(text)) problems.push(`${where}: dir="auto" on prose turns a line starting with a Latin word left to right`);
    if (/style=\{\{/.test(text)) problems.push(`${where}: inline style (the Content-Security-Policy refuses it)`);
  }
  return problems;
}

const ENTITIES = { amp: '&', lt: '<', gt: '>', quot: '"', '#x27': "'", '#39': "'", nbsp: ' ' };

/** Visible text of a page plus the text of title, meta content and alt. */
export function pageText(html) {
  const attrs = [...html.matchAll(/\s(?:content|alt|title|aria-label)="([^"]*)"/g)].map((m) => m[1]);
  const body = html
    .replace(/<head>[\s\S]*?<\/head>/, (h) => (h.match(/<title>[\s\S]*?<\/title>/)?.[0] ?? ''))
    .replace(/<[^>]+>/g, ' ');
  return [body, ...attrs]
    .join('\n')
    .replace(/&(amp|lt|gt|quot|#x27|#39|nbsp);/g, (_, e) => ENTITIES[e])
    .replace(/[ \t]+/g, ' ');
}

/** Persian runs of a page: the whole text of a Persian page, the rtl blocks of others. */
function persianText(html, lang) {
  if (lang === 'fa') return pageText(html);
  return [...html.matchAll(/<p lang="fa" dir="rtl">([\s\S]*?)<\/p>/g)].map((m) => pageText(m[1])).join('\n');
}

const count = (html, tag) => (html.match(new RegExp(`<${tag}[\\s>]`, 'g')) ?? []).length;

/** Checks a built site. */
export function checkBuilt(dist, { fixture = false, banner = PREVIEW_BANNER, base = '/daal/' } = {}) {
  const problems = [];
  const catalog = JSON.parse(readFileSync(join(HERE, fixture ? 'fixtures/catalog.preview.json' : 'src/published.json'), 'utf8'));
  const hashes = new Set(catalog.files.map((f) => f.sha256));
  const repo = /href="(https:\/\/github\.com\/[^/"]+\/[^/"]+)"/;
  const pages = walk(dist, ['.html']);
  if (pages.length === 0) problems.push(`${dist}: no page was built`);
  let repoUrl = '';
  for (const f of pages) {
    const where = relative(dist, f);
    const html = readFileSync(f, 'utf8');
    const lang = /^<!DOCTYPE html>\n<html lang="(fa|en)"/.exec(html)?.[1];
    const is404 = where === '404.html';
    if (!lang) problems.push(`${where}: no static lang on <html>`);
    if (lang === 'fa' && !html.includes('<html lang="fa" dir="rtl">')) problems.push(`${where}: a Persian page without dir="rtl"`);
    if (lang === 'en' && !html.includes('<html lang="en" dir="ltr">')) problems.push(`${where}: an English page without dir="ltr"`);
    if (/<script/i.test(html)) problems.push(`${where}: the site ships no script`);
    if (/dir="auto"/.test(html)) problems.push(`${where}: dir="auto"`);
    if (/\sstyle="/.test(html)) problems.push(`${where}: inline style`);
    if (!/<title>[^<]+<\/title>/.test(html)) problems.push(`${where}: no title`);
    if (!is404 && !/<meta name="description" content="[^"]+"/.test(html)) problems.push(`${where}: no description`);
    // Only this site's own files load; the only outside links are GitHub's.
    for (const m of html.matchAll(/\s(src|href)="([^"]*)"/g)) {
      const [, attr, url] = m;
      if (/^https?:/.test(url)) {
        if (attr === 'src' || !url.startsWith('https://github.com/')) problems.push(`${where}: outside address ${url}`);
        const r = repo.exec(` href="${url}"`)?.[1];
        if (r) {
          if (repoUrl && r !== repoUrl) problems.push(`${where}: links to two repositories (${repoUrl}, ${r})`);
          repoUrl ||= r;
        }
      } else if (!url.startsWith(base) && !url.startsWith('#')) {
        problems.push(`${where}: ${attr}="${url}" is not under ${base} (it breaks on nested pages and on the 404 page)`);
      }
    }
    // The 404 page holds a Persian line, so it loads the Persian stylesheet.
    if (lang === 'en' && !is404 && /Vazirmatn|fa-[0-9a-f]{8}\.css/.test(html)) problems.push(`${where}: an English page loads the Persian font`);
    const hasBanner = html.includes(banner.fa) || html.includes(banner.en);
    if (fixture && !is404 && !hasBanner) problems.push(`${where}: the preview banner is missing`);
    if (!fixture && hasBanner) problems.push(`${where}: the preview banner is on a real page`);
    const text = pageText(html);
    for (const p of claimProblems(text)) problems.push(`${where}: ${p}`);
    for (const p of personalDataProblems(text, hashes)) problems.push(`${where}: ${p}`);
    if (lang) for (const p of persianProblems(persianText(html, lang))) problems.push(`${where}: ${p}`);
    // Persian prose uses Persian digits: a Latin digit inside Persian
    // words (outside code, file names and hashes) is a slip.
    if (lang === 'fa') {
      const prose = html
        .replace(/<(code|pre|bdi|dl)[\s>][\s\S]*?<\/\1>/g, ' ')
        .replace(/<[^>]+dir="ltr"[^>]*>[\s\S]*?<\/[a-z]+>/g, ' ')
        .replace(/<head>[\s\S]*?<\/head>/, ' ')
        .replace(/<[^>]+>/g, ' ');
      for (const m of prose.matchAll(/[آ-ی‌]+ ?[0-9]+ ?[آ-ی]+/g)) {
        if (/(Ubuntu|Debian|Windows|Android)/.test(m[0])) continue;
        problems.push(`${where}: a Latin number in Persian prose: ${JSON.stringify(m[0])}`);
      }
    }
  }
  // Every local address a page or a stylesheet uses is a file in the build.
  const exists = (url) => {
    const path = url.slice(base.length).replace(/[?#].*$/, '');
    const f = join(dist, path);
    return existsSync(f) && (statSync(f).isFile() || existsSync(join(f, 'index.html')));
  };
  for (const f of pages) {
    const html = readFileSync(f, 'utf8');
    for (const m of html.matchAll(/\s(?:src|href)="([^"#]*)(?:#[^"]*)?"/g)) {
      if (m[1].startsWith(base) && !exists(m[1])) problems.push(`${relative(dist, f)}: ${m[1]} is not in the build`);
    }
  }
  for (const f of walk(dist, ['.css'])) {
    for (const m of readFileSync(f, 'utf8').matchAll(/url\((['"]?)([^'")]+)\1\)/g)) {
      if (!m[2].startsWith(base) || !exists(m[2])) problems.push(`${relative(dist, f)}: url(${m[2]}) is not in the build`);
    }
  }
  // fa and en pages have the same structure.
  for (const f of pages) {
    const where = relative(dist, f);
    if (!where.startsWith('fa/')) continue;
    const twin = join(dist, 'en', where.slice(3));
    if (!existsSync(twin)) {
      problems.push(`${where}: no English page`);
      continue;
    }
    // The main content only: the Persian footer also links the font's licence.
    const main = (html) => /<main[\s\S]*<\/main>/.exec(html)?.[0] ?? '';
    const a = main(readFileSync(f, 'utf8'));
    const b = main(readFileSync(twin, 'utf8'));
    for (const tag of ['h1', 'h2', 'h3', 'li', 'details', 'pre', 'a', 'section']) {
      if (count(a, tag) !== count(b, tag)) problems.push(`${where}: ${count(a, tag)} <${tag}> in Persian, ${count(b, tag)} in English`);
    }
  }
  for (const f of walk(join(dist, 'en'), ['.html'])) {
    const where = relative(dist, f);
    if (!existsSync(join(dist, 'fa', where.slice(3)))) problems.push(`${where}: no Persian page`);
  }
  return problems;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const problems = checkSources();
  const dist = process.argv[2];
  if (dist) problems.push(...checkBuilt(dist, { fixture: process.env.DAAL_LANDING_FIXTURE === '1' }));
  for (const p of problems) console.error(`check-text: ${p}`);
  if (problems.length) process.exit(1);
  console.log(`check-text: ok${dist ? ` (sources and ${dist})` : ' (sources)'}`);
}
