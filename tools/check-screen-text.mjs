#!/usr/bin/env node
// check-screen-text.mjs: keeps the screen-text rule (docs/style/screen-text.md).
//
//   node tools/check-screen-text.mjs                 check; exit 1 on a problem
//   node tools/check-screen-text.mjs --prune         drop entries from "debt" and "fold" that are fixed or gone
//   node tools/check-screen-text.mjs --add-fold pub.x.details
//   node tools/check-screen-text.mjs --drop-fold pub.x.details
//   node tools/check-screen-text.mjs --add-exception 'pub.x.consent=why it must be long'
//   node tools/check-screen-text.mjs --list-debt     print the debt keys with their counts
//
// Budget: tools/screen-text-budget.json.
//   visible_max  English words a visible string may have (split on white space)
//   fold_max     the same for a string shown only inside a closed fold
//   fold         exact keys whose strings sit in a closed fold (no patterns)
//   exceptions   [{key, reason}] strings allowed to be longer (very few)
//   debt         keys over their limit today; the list may only shrink
// A Persian string may have its key's limit plus 2 words.
//
// Fails when: a string is over its limit and is neither an exception nor
// in debt; a key in fold, exceptions or debt no longer exists or no longer
// needs to be there (so the lists only shrink; --prune fixes debt and fold);
// a fold entry is not an exact key; a key is listed twice.
//
// --add-fold takes one existing key whose English or Persian is over
// visible_max; it refuses a pattern ('*'), an empty argument, a missing key
// and a key that needs no fold. --drop-fold removes one fold entry (for a
// line that is no longer in a fold, even if it is still long).
//
// The string files read are the ones the app loads (client-ui/src/lib/i18n.ts):
// client-ui/src/i18n/{en,fa}.json and client-shared/i18n/{desktop,onboarding,d2-extra}.{en,fa}.json.
// Not read: client-shared/i18n/{en,fa}.json (a stale fork nothing loads) and
// mobile.{en,fa}.json (not loaded by the app). Keys starting with '$' are skipped.
//
// --prune, --add-fold, --drop-fold and --add-exception rewrite the budget under
// the same lock as build/finish/calm-text/setstr.py (.git/daal-strings.lock), so
// agents working in parallel never lose each other's change.

import { readFileSync, writeFileSync, renameSync, existsSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve, isAbsolute } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const BUDGET = join(ROOT, 'tools/screen-text-budget.json');
const FILES = [
    ['client-ui/src/i18n/en.json', 'client-ui/src/i18n/fa.json'],
    ['client-shared/i18n/desktop.en.json', 'client-shared/i18n/desktop.fa.json'],
    ['client-shared/i18n/onboarding.en.json', 'client-shared/i18n/onboarding.fa.json'],
    ['client-shared/i18n/d2-extra.en.json', 'client-shared/i18n/d2-extra.fa.json'],
];
const FA_SLACK = 2;

const args = process.argv.slice(2);
const words = (s) => (typeof s === 'string' ? s.split(/\s+/).filter(Boolean).length : 0);

function loadBudget() {
    const b = JSON.parse(readFileSync(BUDGET, 'utf8'));
    b.fold ??= [];
    b.exceptions ??= [];
    b.debt ??= [];
    return b;
}

function saveBudget(b) {
    b.debt = [...new Set(b.debt)].sort();
    b.fold = [...new Set(b.fold)].sort();
    b.exceptions.sort((x, y) => (x.key < y.key ? -1 : x.key > y.key ? 1 : 0));
    const tmp = BUDGET + '.tmp';
    writeFileSync(tmp, JSON.stringify(b, null, 2) + '\n');
    renameSync(tmp, BUDGET);
}

/** rows: [{key, file, en, enWords, fa, faWords}] one per key per file. */
function loadStrings() {
    const rows = [];
    for (const [enRel, faRel] of FILES) {
        const en = JSON.parse(readFileSync(join(ROOT, enRel), 'utf8'));
        const fa = existsSync(join(ROOT, faRel)) ? JSON.parse(readFileSync(join(ROOT, faRel), 'utf8')) : {};
        for (const [key, v] of Object.entries(en)) {
            if (key.startsWith('$') || typeof v !== 'string') continue;
            const f = typeof fa[key] === 'string' ? fa[key] : '';
            rows.push({ key, file: enRel, faFile: faRel, en: v, enWords: words(v), fa: f, faWords: words(f) });
        }
    }
    return rows;
}

/** A fold entry is an exact key; a pattern never matches anything. */
function matchesFold(key, fold) {
    return fold.includes(key);
}

/** Why a fold entry should not be there, or '' when it is needed. */
function foldProblem(p, b, rows) {
    if (typeof p !== 'string' || !p.trim()) return 'is empty';
    if (p.includes('*')) return 'is a pattern; fold takes exact keys only';
    const hit = rows.filter((r) => r.key === p);
    if (!hit.length) return 'no such key';
    if (!hit.some((r) => r.enWords > b.visible_max || r.faWords > b.visible_max + FA_SLACK))
        return `none of its strings is over ${b.visible_max} words`;
    return '';
}

/** Evaluate every row against the budget. */
function evaluate(b, rows) {
    const limitOf = (key) => (matchesFold(key, b.fold) ? b.fold_max : b.visible_max);
    const overKeys = new Map(); // key -> [{row, lang, words, limit}]
    for (const r of rows) {
        const lim = limitOf(r.key);
        const hits = [];
        if (r.enWords > lim) hits.push({ r, lang: 'en', n: r.enWords, lim });
        if (r.faWords > lim + FA_SLACK) hits.push({ r, lang: 'fa', n: r.faWords, lim: lim + FA_SLACK });
        if (hits.length) overKeys.set(r.key, [...(overKeys.get(r.key) ?? []), ...hits]);
    }
    return { overKeys, limitOf };
}

function lockPath() {
    const g = spawnSync('git', ['-C', ROOT, 'rev-parse', '--git-common-dir'], { encoding: 'utf8' });
    if (g.status === 0) {
        let d = g.stdout.trim();
        if (!isAbsolute(d)) d = join(ROOT, d);
        return join(d, 'daal-strings.lock');
    }
    return join(ROOT, '.daal-strings.lock');
}

/** Re-run this script under flock unless already inside it. */
function underLock() {
    if (process.env.DAAL_STRINGS_LOCKED === '1') return false;
    const r = spawnSync('flock', [lockPath(), process.execPath, fileURLToPath(import.meta.url), ...args], {
        stdio: 'inherit',
        env: { ...process.env, DAAL_STRINGS_LOCKED: '1' },
    });
    if (r.error) {
        console.error('check-screen-text: could not run flock: ' + r.error.message);
        process.exit(2);
    }
    process.exit(r.status ?? 1);
}

function prune() {
    underLock();
    const b = loadBudget();
    const rows = loadStrings();
    const keys = new Set(rows.map((r) => r.key));
    const exc = new Set(b.exceptions.map((e) => e.key));
    const foldKeep = [];
    const foldDropped = [];
    for (const p of b.fold) {
        const why = foldProblem(p, b, rows);
        if (why) foldDropped.push([p, why]);
        else foldKeep.push(p);
    }
    b.fold = foldKeep;
    // Debt is judged against the fold list as it is after this prune.
    const { overKeys } = evaluate(b, rows);
    const keep = [];
    const dropped = [];
    for (const k of b.debt) {
        if (keys.has(k) && overKeys.has(k) && !exc.has(k)) keep.push(k);
        else dropped.push(k);
    }
    b.debt = keep;
    saveBudget(b);
    for (const k of dropped) console.log(`pruned  ${k}`);
    for (const [p, why] of foldDropped) console.log(`pruned  fold ${p}  (${why})`);
    console.log(
        `check-screen-text: pruned ${dropped.length} key(s) from debt, ${keep.length} left; ` +
            `${foldDropped.length} fold entr${foldDropped.length === 1 ? 'y' : 'ies'} dropped, ${b.fold.length} left`,
    );
}

function addFold(p) {
    underLock();
    const b = loadBudget();
    const key = typeof p === 'string' ? p.trim() : '';
    const why = foldProblem(key, b, loadStrings());
    if (why) {
        console.error(`check-screen-text: --add-fold '${key}' refused: ${why}`);
        process.exit(2);
    }
    if (!b.fold.includes(key)) b.fold.push(key);
    saveBudget(b);
    console.log(`fold    ${key}`);
}

function dropFold(p) {
    underLock();
    const b = loadBudget();
    const key = typeof p === 'string' ? p.trim() : '';
    if (!key || !b.fold.includes(key)) {
        console.error(`check-screen-text: --drop-fold '${key}': not in fold`);
        process.exit(2);
    }
    b.fold = b.fold.filter((k) => k !== key);
    saveBudget(b);
    console.log(`unfold  ${key}`);
}

function addException(spec) {
    underLock();
    const i = spec.indexOf('=');
    if (i <= 0 || !spec.slice(i + 1).trim()) {
        console.error("check-screen-text: --add-exception 'key=one line of reason'");
        process.exit(2);
    }
    const key = spec.slice(0, i).trim();
    const reason = spec.slice(i + 1).trim();
    const b = loadBudget();
    b.exceptions = b.exceptions.filter((e) => e.key !== key);
    b.exceptions.push({ key, reason });
    b.debt = b.debt.filter((k) => k !== key);
    saveBudget(b);
    console.log(`exception ${key}: ${reason}`);
}

function check() {
    const b = loadBudget();
    const rows = loadStrings();
    const keys = new Set(rows.map((r) => r.key));
    const { overKeys, limitOf } = evaluate(b, rows);
    const exc = new Set(b.exceptions.map((e) => e.key));
    const debt = new Set(b.debt);
    const problems = [];

    for (const [key, hits] of overKeys) {
        if (exc.has(key) || debt.has(key)) continue;
        for (const h of hits) {
            problems.push(`over    ${key}  ${h.lang} ${h.n} words (limit ${h.lim})  ${h.lang === 'en' ? h.r.file : h.r.faFile}`);
        }
    }
    const dup = (list, name) => {
        const seen = new Set();
        for (const k of list) {
            if (seen.has(k)) problems.push(`twice   ${k}  listed twice in ${name}`);
            seen.add(k);
        }
    };
    dup(b.debt, 'debt');
    dup(b.fold, 'fold');
    dup(b.exceptions.map((e) => e.key), 'exceptions');

    for (const k of b.debt) {
        if (!keys.has(k)) problems.push(`stale   ${k}  in debt but no such key (run --prune)`);
        else if (!overKeys.has(k)) problems.push(`stale   ${k}  in debt but now within its limit (run --prune)`);
        else if (exc.has(k)) problems.push(`stale   ${k}  in debt and in exceptions`);
    }
    for (const e of b.exceptions) {
        if (!e.reason || !String(e.reason).trim()) problems.push(`reason  ${e.key}  exception without a reason`);
        if (!keys.has(e.key)) problems.push(`stale   ${e.key}  in exceptions but no such key`);
        else if (!overKeys.has(e.key)) problems.push(`stale   ${e.key}  in exceptions but now within its limit`);
    }
    for (const p of b.fold) {
        const why = foldProblem(p, b, rows);
        if (why) problems.push(`stale   ${p}  in fold but ${why} (run --prune)`);
    }

    const faChecked = rows.filter((r) => r.fa).length;
    const overN = overKeys.size;
    const debtN = b.debt.filter((k) => overKeys.has(k)).length;
    for (const p of problems) console.log(p);
    void limitOf;
    console.log(
        `screen-text: ${rows.length} strings checked (+${faChecked} Persian), ${overN} over the limit, ` +
            `${debtN} in debt, ${b.exceptions.length} exceptions, ${b.fold.length} fold keys` +
            (problems.length ? `: ${problems.length} problem(s)` : ': ok'),
    );
    process.exit(problems.length ? 1 : 0);
}

function listDebt() {
    const b = loadBudget();
    const rows = loadStrings();
    const { overKeys } = evaluate(b, rows);
    for (const k of b.debt) {
        const h = overKeys.get(k) ?? [];
        console.log(`${k}  ${h.map((x) => `${x.lang} ${x.n}/${x.lim}`).join(' ')}`);
    }
}

const at = (flag) => {
    const i = args.indexOf(flag);
    return i >= 0 ? args[i + 1] : undefined;
};
if (args.includes('-h') || args.includes('--help')) {
    const src = readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n');
    console.log(src.slice(1, src.findIndex((l) => l.startsWith('import'))).map((l) => l.replace(/^\/\/ ?/, '')).join('\n').trim());
} else if (args.includes('--prune')) prune();
else if (args.includes('--add-fold')) addFold(at('--add-fold') ?? '');
else if (args.includes('--drop-fold')) dropFold(at('--drop-fold') ?? '');
else if (args.includes('--add-exception')) addException(at('--add-exception') ?? '');
else if (args.includes('--list-debt')) listDebt();
else check();
