#!/usr/bin/env node
// screen-words.mjs: how many words every harness screen shows, at phone size,
// in English and Persian. The measurement of the CALM-TEXT pass.
//
//   node tools/screen-words.mjs --out <dir> [--only=a,b] [--lang=en|fa] [--skip-build] [--jobs=N]
//
// For every scenario of client-ui/src/harness/scenarios.ts (read by bundling
// the file with the esbuild in client-ui/node_modules, so ids made in loops
// count too) and each language, it opens /?harness=<id>&nopicker=1 in
// headless Chrome at 390x844 (mobile, touch), with the language set the way
// the app keeps it (localStorage 'daal.locale_pref', written before the page
// loads), waits for the drive steps (the root's data-harness-drive becomes
// "done" or "failed:<n>", or 25 s pass), then records:
//   words        words in the innerText of #root: what a person sees with every
//                fold closed (a closed <details> is not in innerText), the whole
//                scrollable page, not only the first screenful
//   no_buttons   the same without the labels of buttons, links, tabs and fold toggles
//   long_blocks  lines of that text longer than 14 words
//   sheet_words  words in the topmost open sheet or dialog (role="dialog"), else null;
//                "words" counts the page behind the sheet as well
//   a PNG of the first screenful: <out>/<lang>/<id>.png
// Output: <out>/words.json (one row per scenario and language, with the text)
// and <out>/words.md (a table, heaviest first). With --only, rows already in
// <out>/words.json for other scenarios are kept, so a few can be refreshed.
//
// The build (sync-i18n, then vite build into client-ui/dist) is a heavy job:
// run this through tools/heavy.sh. --skip-build serves whatever client-ui/dist
// holds now, which may be older than the string files. Nothing leaves
// 127.0.0.1: the pages are served by a small static server started here.

import { spawn, spawnSync } from 'node:child_process';
import { createServer } from 'node:http';
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync, existsSync, rmSync, statSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { dirname, join, resolve, extname, normalize } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const UI = join(ROOT, 'client-ui');
const DIST = join(UI, 'dist');
const CHROME = '/usr/bin/google-chrome';
const W = 390;
const H = 844;
const LONG = 14;
const DRIVE_TIMEOUT_MS = 25_000;

// ---- args ------------------------------------------------------------
const argv = process.argv.slice(2);
const opt = (name) => {
    const eq = argv.find((a) => a.startsWith(`--${name}=`));
    if (eq) return eq.slice(name.length + 3);
    const i = argv.indexOf(`--${name}`);
    return i >= 0 && argv[i + 1] && !argv[i + 1].startsWith('--') ? argv[i + 1] : undefined;
};
if (argv.includes('-h') || argv.includes('--help')) {
    const src = readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n');
    console.log(src.slice(1, src.findIndex((l) => l.startsWith('import'))).map((l) => l.replace(/^\/\/ ?/, '')).join('\n').trim());
    process.exit(0);
}
const OUT = resolve(opt('out') ?? join(ROOT, 'tools/screenshots/words'));
const ONLY = opt('only') ? opt('only').split(',').map((s) => s.trim()).filter(Boolean) : null;
const LANGS = opt('lang') ? [opt('lang')] : ['en', 'fa'];
const SKIP_BUILD = argv.includes('--skip-build');
const JOBS = Math.max(1, Math.min(6, Number(opt('jobs') ?? 3)));
for (const l of LANGS) if (l !== 'en' && l !== 'fa') { console.error(`--lang must be en or fa, not ${l}`); process.exit(2); }

// ---- scenarios -------------------------------------------------------
async function loadScenarios() {
    const require = createRequire(join(UI, 'package.json'));
    const esbuild = require('esbuild');
    const r = await esbuild.build({
        entryPoints: [join(UI, 'src/harness/scenarios.ts')],
        bundle: true, format: 'esm', platform: 'node', write: false, logLevel: 'error',
    });
    const dir = mkdtempSync(join(tmpdir(), 'screen-words-'));
    const file = join(dir, 'scenarios.mjs');
    writeFileSync(file, r.outputFiles[0].text);
    try {
        const m = await import(pathToFileURL(file).href);
        return m.SCENARIOS.map((s) => ({ id: s.id, title: s.title, screen: s.screen }));
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
}

// ---- static server -----------------------------------------------------
const MIME = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css',
    '.json': 'application/json', '.png': 'image/png', '.svg': 'image/svg+xml', '.ico': 'image/x-icon',
    '.woff': 'font/woff', '.woff2': 'font/woff2', '.ttf': 'font/ttf', '.wasm': 'application/wasm', '.webp': 'image/webp' };
function serve() {
    return new Promise((res) => {
        const srv = createServer((req, rsp) => {
            let p = decodeURIComponent(new URL(req.url, 'http://x').pathname);
            p = normalize(p).replace(/^(\.\.[/\\])+/, '');
            let f = join(DIST, p);
            if (!f.startsWith(DIST) || !existsSync(f) || statSync(f).isDirectory()) f = join(DIST, 'index.html');
            rsp.writeHead(200, { 'content-type': MIME[extname(f)] ?? 'application/octet-stream', 'cache-control': 'no-store' });
            rsp.end(readFileSync(f));
        });
        srv.listen(0, '127.0.0.1', () => res(srv));
    });
}

// ---- chrome over the DevTools protocol --------------------------------
async function startChrome() {
    const prof = mkdtempSync(join(tmpdir(), 'screen-words-chrome-'));
    const proc = spawn(CHROME, [
        '--headless=new', '--no-sandbox', '--disable-gpu', '--hide-scrollbars', '--mute-audio',
        '--disable-dev-shm-usage', '--disable-extensions', '--no-first-run', '--no-default-browser-check',
        '--disable-background-networking', '--disable-component-update', '--disable-sync',
        '--disable-renderer-backgrounding', '--disable-background-timer-throttling', '--disable-backgrounding-occluded-windows',
        `--user-data-dir=${prof}`, '--remote-debugging-address=127.0.0.1', '--remote-debugging-port=0', 'about:blank',
    ], { stdio: ['ignore', 'ignore', 'pipe'] });
    proc.stderr.on('data', () => {});
    const portFile = join(prof, 'DevToolsActivePort');
    const end = Date.now() + 20_000;
    while (!existsSync(portFile) || readFileSync(portFile, 'utf8').split('\n').length < 2) {
        if (Date.now() > end) throw new Error('chrome did not start (no DevToolsActivePort)');
        await new Promise((r) => setTimeout(r, 100));
    }
    const [port, path] = readFileSync(portFile, 'utf8').trim().split('\n');
    const ws = new WebSocket(`ws://127.0.0.1:${port}${path}`);
    await new Promise((r, j) => { ws.onopen = r; ws.onerror = () => j(new Error('devtools socket failed')); });
    let seq = 0;
    const pending = new Map();
    ws.onmessage = (ev) => {
        const m = JSON.parse(typeof ev.data === 'string' ? ev.data : ev.data.toString());
        if (m.id != null && pending.has(m.id)) {
            const { res, rej } = pending.get(m.id);
            pending.delete(m.id);
            if (m.error) rej(new Error(`${m.error.message}`)); else res(m.result);
        }
    };
    const send = (method, params = {}, sessionId) => new Promise((res, rej) => {
        const id = ++seq;
        pending.set(id, { res, rej });
        ws.send(JSON.stringify(sessionId ? { id, method, params, sessionId } : { id, method, params }));
    });
    const stop = () => {
        try { ws.close(); } catch { /* */ }
        try { proc.kill('SIGKILL'); } catch { /* */ }
        setTimeout(() => rmSync(prof, { recursive: true, force: true }), 500);
    };
    return { send, stop };
}

// Runs in the page. Keep it self-contained.
const MEASURE = `(() => {
    const root = document.getElementById('root') || document.body;
    const text = (root.innerText || '').replace(/\\u00a0/g, ' ');
    const count = (s) => (s || '').split(/\\s+/).filter(Boolean).length;
    const SEL = 'button, a, [role="button"], [role="tab"], [role="link"], [role="menuitem"], summary, [data-button]';
    const all = [...root.querySelectorAll(SEL)].filter((el) => el.getClientRects().length > 0);
    const outer = all.filter((el) => !all.some((o) => o !== el && o.contains(el)));
    const buttonWords = outer.reduce((n, el) => n + count(el.innerText), 0);
    const lines = text.split('\\n').map((l) => l.trim()).filter(Boolean);
    const long = lines.filter((l) => count(l) > ${LONG});
    const dialogs = [...root.querySelectorAll('[role="dialog"]')].filter((el) => el.getClientRects().length > 0);
    const sheet = dialogs.length ? count(dialogs[dialogs.length - 1].innerText) : null;
    return {
        sheet_words: sheet,
        drive: document.documentElement.getAttribute('data-harness-drive'),
        lang: document.documentElement.lang, dir: document.documentElement.dir,
        words: count(text), button_words: buttonWords, no_buttons: Math.max(0, count(text) - buttonWords),
        long_blocks: long.length, long_lines: long, text,
    };
})()`;

async function measureOne(cdp, base, sc, lang, outDir) {
    const { browserContextId } = await cdp.send('Target.createBrowserContext', { disposeOnDetach: true });
    const { targetId } = await cdp.send('Target.createTarget', { url: 'about:blank', browserContextId, width: W, height: H });
    const { sessionId: s } = await cdp.send('Target.attachToTarget', { targetId, flatten: true });
    const send = (m, p) => cdp.send(m, p, s);
    const started = Date.now();
    try {
        await send('Page.enable');
        await send('Emulation.setDeviceMetricsOverride', { width: W, height: H, deviceScaleFactor: 1, mobile: true });
        await send('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 });
        await send('Emulation.setFocusEmulationEnabled', { enabled: true }).catch(() => {});
        await send('Page.addScriptToEvaluateOnNewDocument', {
            source: `try { localStorage.setItem('daal.locale_pref', ${JSON.stringify(lang)}); } catch (e) {}`,
        });
        await send('Page.navigate', { url: `${base}/?harness=${encodeURIComponent(sc.id)}&nopicker=1` });
        let drive = null;
        const end = Date.now() + DRIVE_TIMEOUT_MS;
        while (Date.now() < end) {
            await new Promise((r) => setTimeout(r, 150));
            const r = await send('Runtime.evaluate', {
                expression: `document.readyState === 'complete' ? document.documentElement.getAttribute('data-harness-drive') : null`,
                returnByValue: true,
            }).catch(() => null);
            drive = r?.result?.value ?? null;
            if (drive === 'done' || (drive && drive.startsWith('failed'))) break;
        }
        // let the last tap's render and the fonts land
        await send('Runtime.evaluate', { expression: 'document.fonts ? document.fonts.ready.then(() => 1) : 1', awaitPromise: true, returnByValue: true }).catch(() => {});
        await new Promise((r) => setTimeout(r, 350));
        const m = (await send('Runtime.evaluate', { expression: MEASURE, returnByValue: true })).result.value;
        const shot = await send('Page.captureScreenshot', { format: 'png' });
        writeFileSync(join(outDir, lang, `${sc.id}.png`), Buffer.from(shot.data, 'base64'));
        return {
            id: sc.id, title: sc.title, screen: sc.screen, lang,
            drive: m.drive ?? drive ?? 'timeout', page_lang: m.lang,
            words: m.words, no_buttons: m.no_buttons, button_words: m.button_words,
            long_blocks: m.long_blocks, sheet_words: m.sheet_words, long_lines: m.long_lines, text: m.text,
            ms: Date.now() - started,
        };
    } catch (e) {
        return { id: sc.id, title: sc.title, screen: sc.screen, lang, drive: 'error', error: String(e.message ?? e), ms: Date.now() - started };
    } finally {
        await cdp.send('Target.closeTarget', { targetId }).catch(() => {});
        await cdp.send('Target.disposeBrowserContext', { browserContextId }).catch(() => {});
    }
}

function writeReport(rows) {
    const order = { en: 0, fa: 1 };
    rows.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : order[a.lang] - order[b.lang]));
    writeFileSync(join(OUT, 'words.json'), JSON.stringify(rows, null, 1) + '\n');
    const by = new Map();
    for (const r of rows) {
        if (!by.has(r.id)) by.set(r.id, { id: r.id, title: r.title });
        by.get(r.id)[r.lang] = r;
    }
    const list = [...by.values()].sort((a, b) =>
        Math.max(b.en?.words ?? 0, b.fa?.words ?? 0) - Math.max(a.en?.words ?? 0, a.fa?.words ?? 0) || (a.id < b.id ? -1 : 1));
    const cell = (r) => (r ? (r.error ? 'error' : `${r.words} | ${r.no_buttons} | ${r.long_blocks} | ${r.sheet_words ?? ''}`) : '- | - | - | -');
    const flag = (x) => [x.en, x.fa].filter((r) => r && r.drive !== 'done').map((r) => `${r.lang}: ${r.drive}`).join(', ');
    const tot = (lang, f) => rows.filter((r) => r.lang === lang && !r.error).reduce((n, r) => n + r[f], 0);
    const cnt = (lang) => rows.filter((r) => r.lang === lang && !r.error).length;
    const md = [
        '# Words on every harness screen, phone size (390x844)',
        '',
        `Made by tools/screen-words.mjs on ${new Date().toISOString().slice(0, 16).replace('T', ' ')} UTC.`,
        '"words": the visible text of the screen with every fold closed (all of the page, not only the first screenful).',
        '"no btn": without button, link, tab and fold labels. "long": lines over 14 words. "sheet": words in the open sheet or dialog alone (the page behind it is in "words").',
        '',
        `Totals: English ${tot('en', 'words')} words over ${cnt('en')} screens (${tot('en', 'no_buttons')} without buttons, ${tot('en', 'long_blocks')} long lines); ` +
            `Persian ${tot('fa', 'words')} words over ${cnt('fa')} screens (${tot('fa', 'no_buttons')} without buttons, ${tot('fa', 'long_blocks')} long lines).`,
        '',
        '| # | scenario | title | en words | en no btn | en long | en sheet | fa words | fa no btn | fa long | fa sheet | drive |',
        '|---|---|---|---|---|---|---|---|---|---|---|---|',
        ...list.map((x, i) => `| ${i + 1} | \`${x.id}\` | ${String(x.title).replace(/\|/g, '/')} | ${cell(x.en)} | ${cell(x.fa)} | ${flag(x)} |`),
        '',
    ];
    writeFileSync(join(OUT, 'words.md'), md.join('\n'));
}

async function main() {
    if (!existsSync(CHROME)) { console.error(`no ${CHROME}`); process.exit(1); }
    if (!SKIP_BUILD) {
        console.log('[build] sync strings, vite build ...');
        let b = spawnSync(process.execPath, [join(ROOT, 'tools/sync-i18n.mjs')], { stdio: 'inherit' });
        if (b.status !== 0) process.exit(b.status ?? 1);
        b = spawnSync('npx', ['vite', 'build', '--logLevel', 'warn'], { cwd: UI, stdio: 'inherit' });
        if (b.status !== 0) { console.error('vite build failed'); process.exit(b.status ?? 1); }
    }
    if (!existsSync(join(DIST, 'index.html'))) { console.error('client-ui/dist has no build; run without --skip-build'); process.exit(1); }
    let scenarios = await loadScenarios();
    if (ONLY) {
        const unknown = ONLY.filter((id) => !scenarios.some((s) => s.id === id));
        if (unknown.length) console.error(`unknown scenario(s): ${unknown.join(', ')}`);
        scenarios = scenarios.filter((s) => ONLY.includes(s.id));
    }
    for (const l of LANGS) mkdirSync(join(OUT, l), { recursive: true });
    const srv = await serve();
    const base = `http://127.0.0.1:${srv.address().port}`;
    const cdp = await startChrome();
    const jobs = scenarios.flatMap((sc) => LANGS.map((lang) => ({ sc, lang })));
    console.log(`[measure] ${scenarios.length} scenario(s) x ${LANGS.join('+')} = ${jobs.length} page(s), ${JOBS} at a time -> ${OUT}`);
    const fresh = [];
    let next = 0;
    let doneN = 0;
    const worker = async () => {
        while (next < jobs.length) {
            const { sc, lang } = jobs[next++];
            const r = await measureOne(cdp, base, sc, lang, OUT);
            fresh.push(r);
            doneN++;
            const note = r.error ? `ERROR ${r.error}` : `${r.words} words, ${r.long_blocks} long${r.drive !== 'done' ? `, drive ${r.drive}` : ''}`;
            console.log(`  [${doneN}/${jobs.length}] ${lang} ${sc.id}: ${note}`);
        }
    };
    try {
        await Promise.all(Array.from({ length: JOBS }, worker));
    } finally {
        cdp.stop();
        srv.close();
    }
    let rows = fresh;
    const prev = join(OUT, 'words.json');
    if (ONLY && existsSync(prev)) {
        const key = (r) => `${r.id}\u0000${r.lang}`;
        const have = new Set(fresh.map(key));
        rows = [...JSON.parse(readFileSync(prev, 'utf8')).filter((r) => !have.has(key(r))), ...fresh];
    }
    writeReport(rows);
    const bad = fresh.filter((r) => r.error || r.drive !== 'done');
    console.log(`[done] ${fresh.length} page(s); ${bad.length} not cleanly driven; ${join(OUT, 'words.md')}`);
    if (fresh.some((r) => r.error)) process.exit(1);
}

main().then(() => process.exit(0), (e) => { console.error(e); process.exit(1); });
