import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath, URL } from 'node:url';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

// The repository the page links to and is served from comes from one
// setting, the same one the release scripts use (tools/release/repo.sh):
// DAAL_RELEASE_REPO when set, else ReleaseRepo in
// publisher/deploy/cloudinit/artifacts.go.
const REPO_ROOT = fileURLToPath(new URL('..', import.meta.url));

function releaseRepo(): string {
  let repo = process.env.DAAL_RELEASE_REPO ?? '';
  if (!repo) {
    const go = readFileSync(join(REPO_ROOT, 'publisher/deploy/cloudinit/artifacts.go'), 'utf8');
    repo = /^const ReleaseRepo = "([^"]*)"$/m.exec(go)?.[1] ?? '';
  }
  if (!/^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+$/.test(repo)) {
    throw new Error(`no usable repository name (${JSON.stringify(repo)}); set DAAL_RELEASE_REPO=owner/name`);
  }
  return repo;
}

const REPO = releaseRepo();

// GitHub Pages serves a project at <owner>.github.io/<name>/. Override
// with VITE_BASE (for example '/').
const BASE = process.env.VITE_BASE ?? `/${REPO.split('/')[1]}/`;

// DAAL_LANDING_FIXTURE=1 is the preview: the page reads the made-up
// catalog in fixtures/ instead of src/published.json, says "Preview" on
// every page, and is written to dist-preview/, never dist/.
// tools/deploy-landing.sh refuses to run with it set.
const FIXTURE = process.env.DAAL_LANDING_FIXTURE === '1';
const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// How the page is made (build.mjs): this config builds src/render.tsx
// for Node (an SSR build); build.mjs runs it, writes one finished HTML
// file per address, and copies the CSS, the font and the images with
// hashed names. No JavaScript is shipped. `vite preview` serves the
// result. Nothing about the release is fetched: a build never reaches
// the network.

export default defineConfig({
  base: BASE,
  // A wrong address is a 404 in `vite preview`, not the home page.
  appType: 'mpa',
  define: {
    __RELEASE_REPO__: JSON.stringify(REPO),
    // The tree's version (the VERSION file), shown in example file names
    // while the catalog is empty.
    __TREE_VERSION__: JSON.stringify(readFileSync(join(REPO_ROOT, 'VERSION'), 'utf8').trim()),
  },
  plugins: [react()],
  resolve: {
    alias: {
      '@branding': here('../client-shared/branding'),
      '@app-i18n': here('../client-ui/src/i18n'),
      '@catalog': FIXTURE ? here('./fixtures/catalog.preview.json') : here('./src/published.json'),
    },
  },
  preview: {
    host: '127.0.0.1',
    port: 4173,
    strictPort: true,
  },
  build: {
    target: ['node20'],
    sourcemap: false,
    minify: false,
    outDir: FIXTURE ? 'dist-preview' : 'dist',
  },
});
