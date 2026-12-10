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
// with VITE_BASE (for example '/' for `npm run dev`).
const BASE = process.env.VITE_BASE ?? `/${REPO.split('/')[1]}/`;

// What the page offers is src/published.json, checked by
// check-downloads.mjs; nothing about the release is fetched here, so a
// build never reaches the network.

export default defineConfig({
  base: BASE,
  define: {
    // Read by downloads.ts.
    __RELEASE_REPO__: JSON.stringify(REPO),
  },
  plugins: [react()],
  resolve: {
    alias: {
      '@branding': fileURLToPath(new URL('../client-shared/branding', import.meta.url)),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 1421,
    strictPort: true,
    fs: { allow: ['..', '../client-shared'] },
  },
  build: {
    target: ['es2022'],
    sourcemap: false,
    minify: 'esbuild',
    outDir: 'dist',
  },
});
