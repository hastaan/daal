import { describe, expect, it } from 'vitest';
import type { PublisherTreeRow, RouteDisplayRow } from '../contract/D2Contract';
import en from '../i18n/d2/d2-extra.en.json';
import fa from '../i18n/d2/d2-extra.fa.json';
import {
    familyAbout,
    familyName,
    familyTags,
    fileBadge,
    fileGlyph,
    fileOrder,
    fileState,
    healthTone,
    maturityBadgeKey,
    meaningfulNickname,
    restingUntilMs,
    scoreTone,
    setupText,
    waysCountText,
    wayGlyph,
    wayState,
    wayStateKey,
    wayTitles,
} from './fileFacts';
import type { RowState } from './networkRows';
import { rowForThisNetwork } from './measured';
import { gradesAreForThisNetwork, parseHostNetwork } from './networkFacts';

const EN = en as Record<string, string>;
const FA = fa as Record<string, string>;
const t = (k: string) => EN[k] ?? k;
const tFa = (k: string) => FA[k] ?? k;
const NOW = 1_800_000_000_000;

const route = (id: string, family: string, over: Partial<RouteDisplayRow> = {}): RouteDisplayRow => ({
    routeId: id,
    publisherId: 'p',
    publisherName: 'Test',
    routeNickname: id,
    trustClass: 'trusted',
    family,
    familyMaturity: 'stable',
    ...over,
});
const file = (routes: RouteDisplayRow[], revoked = false): Pick<PublisherTreeRow, 'cells' | 'revoked'> => ({
    revoked,
    cells: [{ cellIdFpHex: 'default', label: '', families: [], routes }],
});
const idle = (): RowState => 'idle';

describe('family names', () => {
    it('reads the shared names, and never prints a token it does not know', () => {
        expect(familyName(t, 'vless-reality')).toBe('VLESS Reality');
        expect(familyName(t, 'hysteria2')).toBe('Hysteria 2');
        expect(familyName(t, 'websocket-tls')).toBe('WebSocket TLS');
        expect(familyName(t, 'tor-bridge')).toBe('Tor bridge');
        expect(familyName(t, '<script>')).toBe(EN['files.fam.unknown']);
        expect(familyName(tFa, 'tuic')).toBe('TUIC');
    });
    it('has a plain paragraph for every kind a relay mints', () => {
        for (const f of ['vless-reality', 'websocket-tls', 'naive', 'hysteria2', 'tuic', 'anytls', 'shadowsocks', 'wireguard']) {
            expect(familyAbout(t, f)).toBeTruthy();
            expect(familyAbout(tFa, f)).toBeTruthy();
        }
        expect(familyAbout(t, 'nonsense')).toBeUndefined();
    });
});

describe('way titles', () => {
    it('hides the names a relay makes up, keeps the ones a person wrote', () => {
        for (const n of ['r1', 'R4', 'route-1', 'route_12', 'way 3', '2', '', 'vless-reality', 'VLESS Reality']) {
            expect(meaningfulNickname({ routeNickname: n, family: 'vless-reality', routeId: 'x' }, 'VLESS Reality')).toBeUndefined();
        }
        expect(meaningfulNickname({ routeNickname: 'x', family: 'naive', routeId: 'x' })).toBeUndefined();
        expect(meaningfulNickname({ routeNickname: 'Rescue 03', family: 'naive', routeId: 'x' })).toBe('Rescue 03');
        expect(meaningfulNickname({ routeNickname: 'Old WG', family: 'wireguard', routeId: 'x' })).toBe('Old WG');
    });
    it('numbers two ways of one kind and leaves a single one alone', () => {
        const titles = wayTitles(t, [
            route('r1', 'vless-reality'),
            route('r2', 'hysteria2'),
            route('r3', 'vless-reality', { routeNickname: 'Backup' }),
        ]);
        expect(titles.get('r1')).toEqual({ title: 'VLESS Reality · 1' });
        expect(titles.get('r2')).toEqual({ title: 'Hysteria 2' });
        expect(titles.get('r3')).toEqual({ title: 'VLESS Reality · 2', nickname: 'Backup' });
        const faTitles = wayTitles(tFa, [route('r1', 'naive'), route('r2', 'naive')], 'fa');
        expect(faTitles.get('r2')?.title).toBe('Naive · ۲');
    });
});

describe('one way', () => {
    it('says what is running first, then what this build cannot do, then rest, then the grade here', () => {
        const r = route('a', 'naive', { measured: { grade: 'good', samples: 1, carried: 1, failed: 0 } });
        expect(wayState(r, 'connected', NOW)).toBe('in_use');
        expect(wayState(r, 'checking', NOW)).toBe('checking');
        // Running and stopped carrying: "Reconnecting…", as Home says,
        // never "Connecting…" (wave 11, STANDBY-CODE-NO-KICK walk).
        expect(wayState(r, 'lost', NOW)).toBe('lost');
        expect(wayStateKey('lost')).toBe('conn.headline_lost');
        expect(wayGlyph('lost')).toBe('busy');
        expect(wayState({ ...r, familyMaturity: 'unsupported' }, 'idle', NOW)).toBe('unsupported');
        expect(wayState({ ...r, inCooldown: true, cooldownUntilUnixMs: NOW + 1 }, 'idle', NOW)).toBe('resting');
        expect(wayState({ ...r, inCooldown: true, cooldownUntilUnixMs: NOW - 1 }, 'idle', NOW)).toBe('good');
        expect(wayState(r, 'idle', NOW)).toBe('good');
        expect(wayState({ ...r, measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } }, 'idle', NOW)).toBe('untried');
    });
    it('wave 11 walk: a way tried here that got no answer is not "Not tried here yet", and not red', () => {
        const silent = route('s', 'vless-reality', { measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0, lastFailed: true }, healthPct: 100 });
        const ws = wayState(silent, 'idle', NOW);
        expect(ws).toBe('no_answer');
        expect(wayStateKey(ws)).toBe('measure.grade.no_answer');
        expect(wayGlyph(ws)).toBe('none');
        expect(scoreTone(100, ws)).toBe('neutral');
        // Plain unknown stays untried.
        expect(wayState({ ...silent, measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } }, 'idle', NOW)).toBe('untried');
    });
    it('claims nothing about here without a measured block', () => {
        const bare = route('a', 'naive');
        expect(wayState(bare, 'idle', NOW)).toBe('none');
        expect(wayStateKey('none')).toBeUndefined();
        expect(wayGlyph('none')).toBe('none');
        expect(wayState({ ...bare, proven: true }, 'idle', NOW)).toBe('proven');
        // "Worked before" is not a green tick: it may have been elsewhere.
        expect(wayGlyph('proven')).toBe('none');
    });
    it('every state has words in both languages', () => {
        for (const s of ['in_use', 'checking', 'lost', 'unsupported', 'resting', 'good', 'ok', 'slow', 'failing', 'untried', 'no_answer', 'proven'] as const) {
            const k = wayStateKey(s)!;
            expect(EN[k], k).toBeTruthy();
            expect(FA[k], k).toBeTruthy();
        }
    });
    it('writes the setup time in seconds, never 0.0', () => {
        expect(setupText(t, 'en', 380)).toBe('0.4 s');
        expect(setupText(t, 'en', 20)).toBe('0.1 s');
        expect(setupText(t, 'en', 12_400)).toBe('12 s');
        expect(setupText(tFa, 'fa', 2600)).toBe('۲٫۶ ثانیه');
        expect(setupText(t, 'en', undefined)).toBeUndefined();
        expect(setupText(t, 'en', 0)).toBeUndefined();
    });
    it('has a meter only for a score the engine sent', () => {
        expect(healthTone(undefined)).toBeUndefined();
        expect(healthTone(Number.NaN)).toBeUndefined();
        expect(healthTone(0)).toBe('bad');
        expect(healthTone(55)).toBe('warn');
        expect(healthTone(90)).toBe('good');
    });
    it('marks experimental and unsupported kinds only', () => {
        expect(maturityBadgeKey({ familyMaturity: 'experimental' })).toBe('files.way.experimental');
        expect(maturityBadgeKey({ familyMaturity: 'unsupported' })).toBe('files.way.unsupported_short');
        expect(maturityBadgeKey({ familyMaturity: 'stable' })).toBeUndefined();
        expect(maturityBadgeKey({})).toBeUndefined();
    });
});

describe('one file', () => {
    const good = route('g', 'vless-reality', { measured: { grade: 'good', samples: 2, carried: 2, failed: 0 } });
    const fail = route('f', 'hysteria2', { measured: { grade: 'failing', samples: 2, carried: 0, failed: 2 } });
    const untried = route('u', 'tuic', { measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } });
    const resting = route('z', 'naive', { inCooldown: true, cooldownUntilUnixMs: NOW + 60_000 });
    const unsupported = route('w', 'wireguard', { familyMaturity: 'unsupported' });

    it('in use beats everything but a revoked file', () => {
        expect(fileState(file([good, fail]), 'f', idle, NOW)).toBe('in_use');
        expect(fileState(file([good]), 'g', () => 'checking', NOW)).toBe('checking');
        // The way in use stopped carrying: the card says "Reconnecting…"
        // (amber), as Home does, not "Connecting…".
        expect(fileState(file([good]), 'g', () => 'lost', NOW)).toBe('lost');
        expect(fileBadge('lost')).toEqual({ key: 'conn.headline_lost', tone: 'warn' });
        expect(fileGlyph('lost')).toBe('busy');
        expect(fileOrder('lost')).toBe(fileOrder('checking') + 1);
        expect(fileState(file([good], true), 'g', idle, NOW)).toBe('revoked');
    });
    it('wave 11 walk: a file whose ways got no answer here (forgiven) says so, neutral', () => {
        const silent = route('s', 'vless-reality', { measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0, lastFailed: true } });
        expect(fileState(file([silent, untried]), null, idle, NOW)).toBe('no_answer');
        expect(fileState(file([silent]), null, idle, NOW)).toBe('no_answer');
        expect(fileBadge('no_answer')).toEqual({ key: 'measure.grade.no_answer', tone: 'neutral' });
        expect(fileGlyph('no_answer')).toBe('none');
        expect(fileOrder('no_answer')).toBe(fileOrder('untried') - 1);
        // With a real failure the failing / some_failed rules are unchanged:
        // the silent way counts with the untried ones, never as failed.
        expect(fileState(file([fail, silent]), null, idle, NOW)).toBe('some_failed');
        expect(fileState(file([fail, silent, untried]), null, idle, NOW)).toBe('some_failed');
        expect(fileState(file([fail]), null, idle, NOW)).toBe('failing');
        const lapsed = route('l', 'naive', { measured: { grade: 'good', samples: 3, carried: 2, failed: 1, lastFailed: true } });
        expect(fileState(file([lapsed, silent]), null, idle, NOW)).toBe('proven');
        expect(fileState(file([silent, good]), null, idle, NOW)).toBe('works');
        // Plain unknown is still untried.
        expect(fileState(file([untried]), null, idle, NOW)).toBe('untried');
    });
    it('works here only from a grade on this network', () => {
        expect(fileState(file([good, fail]), null, idle, NOW)).toBe('works');
        expect(fileState(file([route('p', 'naive', { proven: true })]), null, idle, NOW)).toBe('proven');
        expect(fileState(file([route('n', 'naive')]), null, idle, NOW)).toBe('none');
    });
    it('REUSED-IP-ALIVE: a way that worked and whose latest check here failed is not "works here"', () => {
        // The walk: the relay was deleted; the file still said "works
        // here" because the grade keeps its word through one failure.
        const lapsed = route('l', 'vless-reality', { measured: { grade: 'good', samples: 3, carried: 2, failed: 1, lastFailed: true } });
        expect(fileState(file([lapsed]), null, idle, NOW)).toBe('proven');
        expect(fileGlyph(fileState(file([lapsed]), null, idle, NOW))).not.toBe('ok');
        expect(fileState(file([lapsed, fail]), null, idle, NOW)).toBe('proven');
        expect(fileState(file([lapsed, untried]), null, idle, NOW)).toBe('proven');
        expect(fileState(file([lapsed, fail, untried]), null, idle, NOW)).toBe('some_failed');
        // Another way that carried last still makes the file work here.
        expect(fileState(file([lapsed, good]), null, idle, NOW)).toBe('works');
        // The way itself: "worked before", not its old grade.
        const ws = wayState(lapsed, 'idle', NOW);
        expect(ws).toBe('proven');
        expect(wayGlyph(ws)).not.toBe('ok');
        // And the kind's tag is not green on it alone.
        expect(familyTags(t, [lapsed], null, NOW)[0].mark).not.toBe('good');
        // Carried again: works here.
        const back = route('l', 'vless-reality', { measured: { grade: 'good', samples: 4, carried: 3, failed: 1 } });
        expect(fileState(file([back]), null, idle, NOW)).toBe('works');
    });
    it('lane B: right after a normal Disconnect on the same network, a way that just carried still works here', () => {
        // The walk (2026-12-12, Sony): Connect, Disconnect, open Files —
        // the card read "Worked before". The service had stopped, the
        // grades were hidden, and the fallback said "Worked before".
        const told = parseHostNetwork({ from_host: true, kind: 'wifi', validated: 1, metered: 0 });
        const afterStop = { connected: false, holding: false, running: false, network_same: true };
        const here = gradesAreForThisNetwork({ android: true, network: told, vpnStatus: afterStop });
        expect(here).toBe(true);
        const justCarried = route('j', 'vless-reality', { proven: true, measured: { grade: 'good', samples: 1, carried: 1, failed: 0 } });
        const row = rowForThisNetwork(justCarried, here);
        expect(fileState(file([row]), null, idle, NOW)).toBe('works');
        expect(fileBadge(fileState(file([row]), null, idle, NOW))?.key).toBe('files.state.works');
        // The same row whose latest try here did not carry (a deleted
        // relay, a silent try): "Worked before", with a grey dot.
        const lapsed = rowForThisNetwork(
            route('j', 'vless-reality', { proven: true, measured: { grade: 'good', samples: 1, carried: 1, failed: 0, lastFailed: true } }),
            here,
        );
        expect(fileState(file([lapsed]), null, idle, NOW)).toBe('proven');
        expect(wayState(lapsed, 'idle', NOW)).toBe('proven');
        expect(wayGlyph(wayState(lapsed, 'idle', NOW))).toBe('none');
        // On another network (no `network_same`) the grades go, as before.
        const moved = gradesAreForThisNetwork({ android: true, network: told, vpnStatus: { connected: false, holding: false } });
        expect(moved).toBe(false);
        expect(rowForThisNetwork(justCarried, moved).measured).toBeUndefined();
    });
    it('the score bars are grey beside "Worked before", and green only where the row may be', () => {
        expect(scoreTone(100, 'proven')).toBe('neutral');
        expect(scoreTone(80, 'proven')).toBe('neutral');
        expect(scoreTone(100, 'good')).toBe('good');
        expect(scoreTone(100, 'in_use')).toBe('good');
        expect(scoreTone(100, 'ok')).toBe('good');
        expect(scoreTone(50, 'ok')).toBe('warn');
        expect(scoreTone(10, 'failing')).toBe('bad');
        // Green bars only beside a green dot (wave 9 review B-bars-1).
        for (const s of ['needs_file', 'untried', 'none', 'unsupported', 'resting', 'slow', 'failing', 'checking', 'lost'] as const) {
            expect(scoreTone(100, s), s).toBe('neutral');
            expect(wayGlyph(s), s).not.toBe('ok');
        }
        expect(scoreTone(50, 'untried')).toBe('warn');
        expect(scoreTone(10, 'proven')).toBe('bad');
        expect(scoreTone(undefined, 'proven')).toBeUndefined();
        expect(scoreTone(Number.NaN, 'good')).toBeUndefined();
    });
    it('"Not working here" only when every usable way failed here', () => {
        expect(fileState(file([fail, unsupported]), null, idle, NOW)).toBe('failing');
        expect(fileState(file([fail, untried]), null, idle, NOW)).toBe('some_failed');
        expect(fileState(file([untried]), null, idle, NOW)).toBe('untried');
    });
    it('a file whose ways all need a new file says so, never "works", whatever was measured', () => {
        // The engine sends a quarantined row with nothing healthy; even
        // a measured block that says good must not make it "works".
        const q = (id: string, over: Partial<RouteDisplayRow> = {}) =>
            route(id, 'vless-reality', { needsNewFile: true, proven: true, measured: { grade: 'good', samples: 2, carried: 2, failed: 0 }, ...over });
        const st = fileState(file([q('a'), q('b', { family: 'naive' })]), null, idle, NOW);
        expect(st).toBe('needs_file');
        expect(fileBadge(st)).toEqual({ key: 'auto.verdict.all_need_new_file.do', tone: 'bad' });
        expect(fileGlyph(st)).toBe('bad');
        expect(EN['auto.verdict.all_need_new_file.do']).toBe('Ask for a new file.');
        expect(FA['auto.verdict.all_need_new_file.do']).toBeTruthy();
        // A quarantined way beside only ways this build cannot dial.
        expect(fileState(file([q('a'), unsupported]), null, idle, NOW)).toBe('needs_file');
        // Beside a usable way, the file is judged by that way alone.
        expect(fileState(file([q('a'), fail]), null, idle, NOW)).toBe('failing');
        expect(fileState(file([q('a'), route('n', 'naive')]), null, idle, NOW)).toBe('none');
        // Each such way says it too, before any grade.
        const ws = wayState(q('a'), 'idle', NOW);
        expect(ws).toBe('needs_file');
        expect(wayStateKey(ws)).toBe('auto.verdict.all_need_new_file.do');
        expect(wayStateKey(ws)).not.toMatch(/^measure\.grade\./);
        expect(wayGlyph(ws)).toBe('bad');
        expect(wayState(q('a'), 'connected', NOW)).toBe('in_use');
    });
    it('resting and unsupported', () => {
        expect(fileState(file([resting, unsupported]), null, idle, NOW)).toBe('resting');
        expect(fileState(file([unsupported]), null, idle, NOW)).toBe('unsupported');
        expect(restingUntilMs([resting, good], NOW)).toBe(NOW + 60_000);
        expect(restingUntilMs([good], NOW)).toBeUndefined();
    });
    it('a green disc only for in use or works here', () => {
        expect(fileGlyph('in_use')).toBe('ok');
        expect(fileGlyph('works')).toBe('ok');
        for (const s of ['proven', 'untried', 'none'] as const) expect(fileGlyph(s)).toBe('none');
        expect(fileGlyph('failing')).toBe('bad');
        expect(fileBadge('none')).toBeUndefined();
        for (const s of ['revoked', 'checking', 'lost', 'in_use', 'works', 'resting', 'failing', 'some_failed', 'untried', 'unsupported', 'proven'] as const) {
            const b = fileBadge(s)!;
            expect(EN[b.key], b.key).toBeTruthy();
            expect(FA[b.key], b.key).toBeTruthy();
        }
    });
    it('lists each kind once, with a count and a mark for here', () => {
        const tags = familyTags(t, [good, route('g2', 'vless-reality'), fail, untried, unsupported, resting], null, NOW);
        expect(tags.map((x) => [x.name, x.count, x.mark])).toEqual([
            ['VLESS Reality', 2, 'good'],
            ['Hysteria 2', 1, 'bad'],
            ['TUIC', 1, 'none'],
            ['WireGuard', 1, 'off'],
            ['Naive', 1, 'warn'],
        ]);
        // The kind of the way in use is marked good even with no grade.
        expect(familyTags(t, [untried], 'u', NOW)[0].mark).toBe('good');
    });
    it('counts ways in words', () => {
        expect(waysCountText(t, 'en', 4)).toBe('4 ways');
        expect(waysCountText(t, 'en', 1)).toBe('1 way');
        expect(waysCountText(tFa, 'fa', 4)).toBe('۴ راه');
    });
});
