#!/usr/bin/env node
// landing/build.mjs: builds the site into dist/ (or dist-preview/ with
// DAAL_LANDING_FIXTURE=1). `npm run build` runs it after `tsc --noEmit`.
//
// 1. Vite builds src/render.tsx for Node (an SSR build into .ssr/), with
//    the aliases and constants of vite.config.ts.
// 2. The CSS, the eagle and the Persian font are copied into assets/ with
//    a content hash in their names; public/ is copied as it is; the font's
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
  mkdirSync(join(OUT, 'assets'), { recursive: true });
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
  const assets = {
    css: hashed('base', 'css', baseCss),
    cssFa: hashed('fa', 'css', faCss),
    eagle,
    fontLicence,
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
