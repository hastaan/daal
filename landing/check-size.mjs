#!/usr/bin/env node
// landing/check-size.mjs: the page stays light (landing/PLAN.md §8).
//
//   node landing/check-size.mjs [dist-dir]
//
// Budgets, gzipped, the Persian font not counted (it loads only on
// Persian pages and is cached):
//   * no JavaScript file at all;
//   * each page's HTML plus the stylesheets it loads: under 20 KB;
//   * each page with its images too: under 60 KB.
// build.mjs runs this after every build.

import { readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

export const PAGE_BUDGET = 20 * 1024;
export const PAGE_WITH_IMAGES_BUDGET = 60 * 1024;

const gz = (buf) => gzipSync(buf, { level: 9 }).length;

function walk(dir) {
  return readdirSync(dir, { recursive: true })
    .map((f) => join(dir, String(f)))
    .filter((f) => statSync(f).isFile());
}

/** Gzipped sizes of every page and asset in `dist`, and what is over budget. */
export function checkSize(dist) {
  const problems = [];
  const files = walk(dist);
  const rel = (f) => relative(dist, f).split('\\').join('/');
  for (const f of files) if (/\.(m?js|cjs)$/.test(f)) problems.push(`${rel(f)}: the site ships no JavaScript`);

  const byName = new Map(files.map((f) => [rel(f), f]));
  // Asset addresses in a page are root-absolute with the base (/daal/assets/x).
  const local = (url) => {
    const m = /\/(assets\/[^"?#]+)$/.exec(url);
    return m ? byName.get(m[1]) : undefined;
  };
  const assetGz = new Map();
  const sizeOf = (f) => {
    if (!assetGz.has(f)) assetGz.set(f, gz(readFileSync(f)));
    return assetGz.get(f);
  };

  const pages = [];
  for (const f of files.filter((x) => x.endsWith('.html'))) {
    const html = readFileSync(f, 'utf8');
    const css = [...html.matchAll(/<link rel="stylesheet" href="([^"]+)"/g)].map((m) => local(m[1])).filter(Boolean);
    const imgs = [...html.matchAll(/<img [^>]*src="([^"]+)"/g)].map((m) => local(m[1])).filter(Boolean);
    const htmlGz = gz(Buffer.from(html));
    const cssGz = css.reduce((n, c) => n + sizeOf(c), 0);
    const imgGz = [...new Set(imgs)].reduce((n, c) => n + sizeOf(c), 0);
    const page = { page: rel(f), htmlGz, cssGz, imgGz, total: htmlGz + cssGz + imgGz };
    pages.push(page);
    if (htmlGz + cssGz > PAGE_BUDGET) problems.push(`${page.page}: HTML and CSS are ${kb(htmlGz + cssGz)} gzipped, over ${kb(PAGE_BUDGET)}`);
    if (page.total > PAGE_WITH_IMAGES_BUDGET) problems.push(`${page.page}: ${kb(page.total)} gzipped with images, over ${kb(PAGE_WITH_IMAGES_BUDGET)}`);
  }
  pages.sort((a, b) => a.page.localeCompare(b.page));
  const assets = files
    .filter((f) => rel(f).startsWith('assets/'))
    .map((f) => ({ file: rel(f), bytes: statSync(f).size, gz: /\.woff2$/.test(f) ? statSync(f).size : sizeOf(f) }));
  return { pages, assets, problems };
}

function kb(n) {
  return `${(n / 1024).toFixed(1)} KB`;
}

export function formatReport({ pages, assets }) {
  const lines = ['gzipped sizes (font not counted in pages):'];
  for (const p of pages) lines.push(`  ${p.page.padEnd(32)} html ${kb(p.htmlGz).padStart(8)}  css ${kb(p.cssGz).padStart(8)}  img ${kb(p.imgGz).padStart(8)}  = ${kb(p.total)}`);
  for (const a of assets) lines.push(`  ${a.file.padEnd(48)} ${kb(a.bytes).padStart(9)} raw  ${kb(a.gz).padStart(9)} gz${a.file.endsWith('.woff2') ? ' (woff2 is compressed already)' : ''}`);
  return lines.join('\n');
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const dist = process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), 'dist');
  const r = checkSize(dist);
  console.log(formatReport(r));
  for (const p of r.problems) console.error(`check-size: ${p}`);
  process.exit(r.problems.length ? 1 : 0);
}
