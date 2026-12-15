import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath, URL } from 'node:url';
import { readFileSync } from 'node:fs';
import { execSync } from 'node:child_process';

// Tauri exposes the dev server URL via env vars; default to 1420.
const host = process.env.TAURI_DEV_HOST;

// Read the single source-of-truth VERSION at the repo root and inject
// it as a compile-time constant. Keeps Settings → Version perfectly in
// sync with the file the release scripts read.
const APP_VERSION = readFileSync(
    fileURLToPath(new URL('../VERSION', import.meta.url)),
    'utf8',
).trim();

// The build's short commit id for the Settings version line (decision
// 24): "0.3.0 (676b630)". tools/release/build-apk.sh exports
// DAAL_BUILD_COMMIT (with "-dirty" when the tree had changes); a dev or
// desktop build asks git, and adds "-dirty" the same way when
// `git status --porcelain` prints anything (VITE-DIRTY); with neither
// the line shows the version alone.
function shortCommit(): string {
    if (process.env.DAAL_BUILD_COMMIT) return process.env.DAAL_BUILD_COMMIT;
    const git = (args: string) =>
        execSync(`git ${args}`, {
            encoding: 'utf8',
            stdio: ['ignore', 'pipe', 'ignore'],
        });
    let id: string;
    try {
        id = git('rev-parse --short=7 HEAD').trim();
    } catch {
        return '';
    }
    if (!id) return '';
    try {
        if (git('status --porcelain').trim() !== '') id += '-dirty';
    } catch {
        // A commit id with an unknown state is still better than none.
    }
    return id;
}

export default defineConfig({
    plugins: [react()],
    clearScreen: false,
    define: {
        __APP_VERSION__: JSON.stringify(APP_VERSION),
        __APP_COMMIT__: JSON.stringify(shortCommit()),
    },
    resolve: {
        alias: {
            // Canonical brand assets live in client-shared/branding/.
            '@branding': fileURLToPath(new URL('../client-shared/branding', import.meta.url)),
            // Canonical contract types live in client-shared/contract/.
            '@contract': fileURLToPath(new URL('../client-shared/contract', import.meta.url)),
            // Canonical design source HTMLs (used by tooling & visual diffs).
            '@designs': fileURLToPath(new URL('../client-shared/designs', import.meta.url)),
            // Shared design tokens.
            '@tokens': fileURLToPath(new URL('../client-shared/tokens', import.meta.url)),
        },
    },
    server: {
        host: host || '127.0.0.1',
        port: 1420,
        strictPort: true,
        watch: { ignored: ['**/src-tauri/**'] },
        // Allow Vite to read files outside the project root (client-shared/).
        fs: { allow: ['..', '../client-shared'] },
    },
    build: {
        // Old phones: a web view that was never updated stays at the
        // version the phone was sold with (an Android 11 image ships
        // about Chrome 83), and in Iran the store that updates it is often
        // out of reach. Built for es2022 the screens stayed blank there.
        // Chrome 83 is the floor: lib/oldWebView.ts fills in what 83-87
        // lack, tsconfig's "lib" (ES2020) keeps newer built-ins out, and
        // index.html says what to update on anything older. Safari 14 is
        // the iOS minimum in tauri.conf.json.
        target: ['chrome83', 'safari14'],
        sourcemap: false,
        // Strip console in release; CC.6 — no telemetry, but be tidy.
        minify: 'esbuild',
    },
});
