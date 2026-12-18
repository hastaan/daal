#!/usr/bin/env node
// landing/build.mjs: builds the site into dist/ (or dist-preview/ with
// DAAL_LANDING_FIXTURE=1). `npm run build` runs it after `tsc --noEmit`.
//
// 1. Vite builds src/render.tsx for Node (an SSR build into .ssr/), with
//    the aliases and constants of vite.config.ts.
// 2. The CSS, the eagle, the Persian font and the guides' screenshots
//    (shots/, listed in src/shots.tsx) are copied into assets/ with a
//    content hash in their names; public/ is copied as it is; the font's
//    licence (OFL.txt) goes next to the font.
// 3. Every page is rendered to finished HTML, one index.html per address,
//    plus /index.html (the Persian home) and /404.html.
// 4. The built pages are checked: text rules (check-text.mjs) and weight
//    (check-size.mjs). A failure fails the build.
//
// No JavaScript is shipped, nothing is fetched, nothing leaves the
// machine.

import { createHash } from 'node:crypto';
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { build, transformWithEsbuild } from 'vite';
import { checkBuilt } from './check-text.mjs';
import { checkSize, formatReport } from './check-size.mjs';

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = join(HERE, '..');
const FIXTURE = process.env.DAAL_LANDING_FIXTURE === '1';
const OUT = join(HERE, FIXTURE ? 'dist-preview' : 'dist');
const SSR = join(HERE, '.ssr');

function hash8(buf) {
  return createHash('sha256').update(buf).digest('hex').slice(0, 8);
}

/** Width and height of a WebP file (lossy, lossless or extended). */
function webpSize(buf) {
  if (buf.toString('ascii', 0, 4) !== 'RIFF' || buf.toString('ascii', 8, 12) !== 'WEBP') throw new Error('not a WebP file');
  const chunk = buf.toString('ascii', 12, 16);
  if (chunk === 'VP8 ') return { width: buf.readUInt16LE(26) & 0x3fff, height: buf.readUInt16LE(28) & 0x3fff };
  if (chunk === 'VP8L') {
    const b = buf.readUInt32LE(21);
    return { width: (b & 0x3fff) + 1, height: ((b >> 14) & 0x3fff) + 1 };
  }
  if (chunk === 'VP8X') return { width: buf.readUIntLE(24, 3) + 1, height: buf.readUIntLE(27, 3) + 1 };
  throw new Error(`unknown WebP chunk ${chunk}`);
}

async function minifyCss(code, name) {
  const r = await transformWithEsbuild(code, name, { loader: 'css', minify: true });
  return r.code;
}

async function main() {
  // 1. The SSR build of the page components.
  rmSync(SSR, { recursive: true, force: true });
  await build({
    configFile: join(HERE, 'vite.config.ts'),
    logLevel: 'warn',
    build: {
      ssr: 'src/render.tsx',
      outDir: SSR,
      emptyOutDir: true,
      copyPublicDir: false,
      rollupOptions: { output: { format: 'es', entryFileNames: 'render.mjs' } },
    },
  });
  const site = await import(pathToFileURL(join(SSR, 'render.mjs')).href);
  if (site.FIXTURE !== FIXTURE) {
    throw new Error(`the catalog's fixture marker (${site.FIXTURE}) does not match DAAL_LANDING_FIXTURE (${FIXTURE})`);
  }
  const base = site.BASE;

  // 2. Files.
  rmSync(OUT, { recursive: true, force: true });
  mkdirSync(join(OUT, 'assets', 'shots'), { recursive: true });
  cpSync(join(HERE, 'public'), OUT, { recursive: true });

  const put = (name, data) => {
    writeFileSync(join(OUT, 'assets', name), data);
    return `${base}assets/${name}`;
  };
  const hashed = (stem, ext, data) => put(`${stem}-${hash8(data)}.${ext}`, data);

  const fontDir = join(ROOT, 'client-ui/src/assets/fonts/vazirmatn');
  const font = readFileSync(join(fontDir, 'Vazirmatn-Variable.woff2'));
  const fontUrl = hashed('Vazirmatn-Variable', 'woff2', font);
  const fontLicence = put('Vazirmatn-OFL.txt', readFileSync(join(fontDir, 'OFL.txt')));

  const eagle = hashed('daal-eagle', 'svg', readFileSync(join(ROOT, 'client-shared/branding/sources/daal-eagle.svg')));

  const baseCss = await minifyCss(readFileSync(join(HERE, 'src/styles/base.css'), 'utf8'), 'base.css');
  const faSrc = readFileSync(join(HERE, 'src/styles/fa.css'), 'utf8');
  if (!faSrc.includes("url('__VAZIRMATN__')")) throw new Error("fa.css lost its url('__VAZIRMATN__')");
  const faCss = await minifyCss(faSrc.replace("url('__VAZIRMATN__')", `url('${fontUrl}')`), 'fa.css');
  // Screenshots: each file listed in src/shots.tsx, with the size the page
  // states; a file in shots/ that no page lists is a mistake too.
  const shots = {};
  const listed = new Set();
  for (const [id, s] of Object.entries(site.SHOTS)) {
    const data = readFileSync(join(HERE, 'shots', s.file));
    const { width, height } = webpSize(data);
    if (width !== s.width || height !== s.height) {
      throw new Error(`shots/${s.file} is ${width}x${height}; src/shots.tsx says ${s.width}x${s.height}`);
    }
    shots[id] = hashed(`shots/${s.file.replace(/\.webp$/, '')}`, 'webp', data);
    listed.add(s.file);
  }
  for (const f of readdirSync(join(HERE, 'shots'))) {
    if (f.endsWith('.webp') && !listed.has(f)) throw new Error(`shots/${f} is not listed in src/shots.tsx`);
  }
  const assets = {
    css: hashed('base', 'css', baseCss),
    cssFa: hashed('fa', 'css', faCss),
    eagle,
    fontLicence,
    shots,
  };

  // 3. Pages.
  const pages = site.renderSite(assets);
  for (const { path, html } of pages) {
    const file = join(OUT, path);
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, html);
  }
  rmSync(SSR, { recursive: true, force: true });

  // 4. Checks on what was built.
  const textProblems = checkBuilt(OUT, { fixture: FIXTURE, banner: site.PREVIEW_BANNER, base });
  const size = checkSize(OUT);
  console.log(formatReport(size));
  const problems = [...textProblems, ...size.problems];
  if (problems.length) {
    for (const p of problems) console.error(`landing build: ${p}`);
    process.exit(1);
  }
  const count = readdirSync(OUT, { recursive: true }).filter((f) => String(f).endsWith('.html')).length;
  console.log(`landing build: ${count} pages in ${OUT}${FIXTURE ? ' (PREVIEW: made-up files)' : ''}`);
}

if (!existsSync(join(HERE, 'node_modules'))) {
  console.error('landing build: run npm ci in landing/ first');
  process.exit(1);
}
main().catch((e) => {
  console.error(e);
  process.exit(1);
});
