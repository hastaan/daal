// Settings, Status, the erase confirm and the shells (spec C5, C6, C8,
// C9), rendered in the miniDom fake against a fake engine.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr, FakeEvent } from '../test/miniDom';
import type { FakeNode, FakeWindow } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

// The Tauri commands CustodyPanel calls; anything else is refused.
const tauri: Record<string, () => unknown> = {};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string) => (tauri[cmd] ? Promise.resolve(tauri[cmd]()) : Promise.reject(`not mocked: ${cmd}`)),
}));

// Tauri events the shells listen to.
const events: Record<string, (e: { payload: unknown }) => void> = {};
vi.mock('@tauri-apps/api/event', () => ({
    listen: async (name: string, fn: (e: { payload: unknown }) => void) => {
        events[name] = fn;
        return () => {
            delete events[name];
        };
    },
}));

// The engine, as the pages see it. Each test sets what it needs.
const fake: Record<string, (...a: unknown[]) => Promise<unknown>> = {};
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));

// Other lanes' pages: the shells only need to know which one is up.
// Home asks "did the engine start?" the way the real page does
// (lib/engineStart.ts), so the erase can be seen to leave no red card;
// `homeHook.report` is its 2 s poll reporting a rejected call.
const homeHook: { report: (e: unknown) => void; mounts: number } = { report: () => {}, mounts: 0 };
vi.mock('./ConnectionPage', async () => {
    const { useEngineStartProblem } = await import('../lib/engineStart');
    const R = await import('react');
    return {
        default: ({ onNavigate }: { onNavigate: (s: string) => void }) => {
            const [problem, report] = useEngineStartProblem();
            homeHook.report = report;
            R.useEffect(() => {
                homeHook.mounts++;
            }, []);
            return (
                <div data-page="connection" data-start-problem={problem ? 'yes' : 'no'}>
                    <button data-button="home-status" onClick={() => onNavigate('status')}>status</button>
                </div>
            );
        },
    };
});
vi.mock('./NetworkPage', () => ({ default: () => <div data-page="network" /> }));
vi.mock('./PublisherPage', () => ({ default: () => <div data-page="publisher" /> }));

let rig: Rig;
let win: FakeWindow;
beforeAll(() => {
    rig = createRig();
    win = rig.win;
    // Prefs reads the global localStorage, devMode the window's.
    const store = new Map<string, string>();
    const ls = {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, String(v)),
        removeItem: (k: string) => void store.delete(k),
        clear: () => store.clear(),
    };
    (globalThis as unknown as { localStorage: unknown }).localStorage = ls;
    (win as unknown as { localStorage: unknown }).localStorage = ls;
});

const React = await import('react');
const { translate } = await import('../lib/i18n');
const { setDeveloperMode, isDeveloperMode } = await import('../lib/devMode');
const { default: SettingsPage } = await import('./SettingsPage');
const { default: StatusPage, healthRollup, failedNow } = await import('./StatusPage');
const { default: PanicWipeDialog } = await import('../components/PanicWipeDialog');
const { default: SubscriptionsPanel, updatedText, outcomeState } = await import('../components/SubscriptionsPanel');
const { default: CustodyPanel, groupAddress } = await import('../components/CustodyPanel');
const { default: MobileShell } = await import('../shell/MobileShell');
const { default: DesktopShell } = await import('../shell/DesktopShell');
const { default: TabletShell } = await import('../shell/TabletShell');
const { formatElapsed } = await import('../shell/StatusStrip');

const t = (k: string) => translate('en', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const text = (root: FakeNode) => root.textContent;
const listRows = (root: FakeNode) => all(root, (n) => n.nodeType === 1 && n.getAttribute('data-list-row') !== null);

function engine(over: Record<string, (...a: unknown[]) => Promise<unknown>> = {}) {
    for (const k of Object.keys(fake)) delete fake[k];
    Object.assign(fake, {
        connectionSummary: async () => ({ state: 'disconnected', mode: 'normal' }),
        versionInfo: async () => ({ engineVersion: 'daal-core 0.9.1', guiVersion: '0.9.0' }),
        setMode: async () => undefined,
        loadedWasmModules: async () => ['hello-https'],
        wasmKillSwitchPubkey: async () => 'abcd',
        setAllowBulkCapable: async () => undefined,
        setAutoPromotion: async () => undefined,
        setExperimentalFamiliesEnabled: async () => undefined,
        diagnostics: async () => ({ version: 'x', mode: 'normal', posture: 'idle', routeCount: 0, bucket: '' }),
        subscriptionList: async () => [],
        subscriptionRefresh: async () => undefined,
        subscriptionRemove: async () => undefined,
        statusPagePayload: async () => ({
            connection: { state: 'connected', mode: 'normal', activeRoute: { routeId: 'r1', publisherName: 'Pars Relays', routeNickname: 'Rescue 03' } },
            why: null,
            pointer: { havePersisted: true, validForDays: 14 },
            routeHealth: [
                { routeId: 'r1', label: 'Pars · Rescue 03', pct: 96, severity: 'ok' },
                { routeId: 'r2', label: 'Friend · May 6', pct: 28, severity: 'bad' },
            ],
            rawDiagnosticsJson: '{"engine":"raw"}',
        }),
        exportDiagnostics: async () => '{"report":1}',
        schedulerStatus: async () => ({ json: '{"tick":1}' }),
        statsRedacted: async () => ({ json: '' }),
        bootstrapStatus: async () => ({ json: '' }),
        throughputSnapshot: async () => ({ upBytesPerSec: null, downBytesPerSec: null }),
        panicWipe: async () => undefined,
        ...over,
    });
}

const settingsProps = {
    t,
    locale: 'en' as const,
    onLocaleChange: () => {},
    publisherEnabled: false,
    onPublisherEnabledChange: () => {},
    appVersion: '0.9.0',
};

beforeEach(() => {
    engine();
    setDeveloperMode(false);
    win.innerWidth = 400;
});
afterEach(async () => {
    for (const k of Object.keys(tauri)) delete tauri[k];
    await rig.unmountAll();
    setDeveloperMode(false);
    vi.unstubAllGlobals();
});

describe('Settings main (C5.1)', () => {
    it('one short list: Status, Language, Theme, Help family connect, Advanced, then Erase on its own', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        const rows = listRows(m.container);
        expect(rows.length).toBeLessThanOrEqual(7);
        const s = text(m.container);
        for (const k of ['page.status.title', 'settings.language.label', 'settings.theme.label', 'settings.publisher.toggle', 'settings.advanced.title', 'settings.erase.row']) {
            expect(s, k).toContain(t(k));
        }
        expect(btn(m.container, 'status-row')).toBeTruthy();
        expect(btn(m.container, 'advanced-row')).toBeTruthy();
        expect(btn(m.container, 'erase')).toBeTruthy();
        // Gone from the main list: the chip row, the mode pill, the fake green dot row.
        expect(s).not.toContain('Diagnostics');
        expect(s).not.toContain('Mode ·');
        expect(s).not.toContain('PIN screen');
    });

    it('start at login: no row where the shell has none', async () => {
        engine({ autostartStatus: async () => ({ available: false, enabled: false, blockedByOs: false }) });
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        await rig.settle();
        expect(btn(m.container, 'autostart-toggle')).toBeFalsy();
        expect(text(m.container)).not.toContain(t('settings.autostart'));
    });

    it('start at login: the switch shows the entry and turns it off and on (M1.4)', async () => {
        const calls: boolean[] = [];
        let on = true;
        engine({
            autostartStatus: async () => ({ available: true, enabled: on, blockedByOs: false }),
            autostartSet: async (v: unknown) => {
                calls.push(v as boolean);
                on = v as boolean;
                return { available: true, enabled: on, blockedByOs: false };
            },
        });
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        await rig.settle();
        expect(text(m.container)).toContain(t('settings.autostart'));
        const sw = () => btn(m.container, 'autostart-toggle')!;
        expect(sw().getAttribute('aria-checked')).toBe('true');
        await rig.click(sw());
        await rig.settle();
        expect(calls).toEqual([false]);
        expect(sw().getAttribute('aria-checked')).toBe('false');
    });

    it('no engine words while developer tools are off, on any Settings page', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        await rig.click(btn(m.container, 'advanced-row'));
        const s = text(m.container);
        expect(s).toContain(t('settings.network.mode'));
        for (const w of ['MASQUE', 'WASM', 'Push rendezvous', 'Experimental', 'Kill-switch']) expect(s, w).not.toContain(w);
    });

    it('the erase row opens the erase confirm (two taps from the Settings tab)', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        await rig.click(btn(m.container, 'erase'));
        expect(byAttr(win.document.body, 'data-panic-dialog')).toBeTruthy();
        expect(text(win.document.body)).toContain('This cannot be undone.');
    });

    it('seven taps on the version line within 3 s switch developer tools on, with a toast; seven more switch them off', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        const v = btn(m.container, 'version')!;
        expect(text(v)).toContain('Daal 0.9.0');
        for (let i = 0; i < 6; i++) await rig.click(v);
        expect(isDeveloperMode()).toBe(false);
        await rig.click(v);
        expect(isDeveloperMode()).toBe(true);
        expect(text(m.container)).toContain(t('ui.dev.on'));
        for (let i = 0; i < 7; i++) await rig.click(btn(m.container, 'version'));
        expect(isDeveloperMode()).toBe(false);
        expect(text(m.container)).toContain(t('ui.dev.off'));
    });

    it('slow taps do not count', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        const now = vi.spyOn(Date, 'now');
        let clock = 1_000_000;
        now.mockImplementation(() => clock);
        for (let i = 0; i < 7; i++) {
            await rig.click(btn(m.container, 'version'));
            clock += 600; // 7 taps over 4.2 s
        }
        now.mockRestore();
        expect(isDeveloperMode()).toBe(false);
    });

    it('the Status row opens Status, and Back returns to the list', async () => {
        const m = await rig.mount(<SettingsPage {...settingsProps} />);
        await rig.click(btn(m.container, 'status-row'));
        expect(byAttr(m.container, 'data-status-page')).toBeTruthy();
        await rig.back();
        expect(byAttr(m.container, 'data-status-page')).toBeNull();
        expect(btn(m.container, 'status-row')).toBeTruthy();
    });

    it('the publisher switch is a real switch and the whole row flips it', async () => {
        const seen: boolean[] = [];
        const m = await rig.mount(<SettingsPage {...settingsProps} onPublisherEnabledChange={(v) => seen.push(v)} />);
        const sw = btn(m.container, 'publisher-toggle')!;
        expect(sw.getAttribute('role')).toBe('switch');
        await rig.click(sw);
        expect(seen).toEqual([true]);
    });
});

describe('Settings → Advanced (C5.2)', () => {
    it('a refused mode change puts the old mode back and says so', async () => {
        engine({ setMode: async () => Promise.reject('refused') });
        const m = await rig.mount(<SettingsPage {...settingsProps} subPage="advanced" onSubPageChange={() => {}} />);
        await rig.click(btn(m.container, 'mode-lifeline'));
        expect(text(m.container)).toContain(t('settings.failed'));
        expect(btn(m.container, 'mode-normal')!.getAttribute('aria-selected')).toBe('true');
    });

    it('developer tools: only switches that do something, a refused one flips back and shows a line, and the card turns itself off', async () => {
        setDeveloperMode(true);
        engine({ setAutoPromotion: async () => Promise.reject('no such setting') });
        const m = await rig.mount(<SettingsPage {...settingsProps} subPage="advanced" onSubPageChange={() => {}} />);
        const s = text(m.container);
        for (const k of ['settings.network.bulk', 'settings.advanced.autopromote', 'settings.advanced.experimental', 'settings.engine_version', 'settings.about.wasm', 'settings.about.killswitch']) {
            expect(s, k).toContain(t(k));
        }
        // SETTINGS-dead, CM-6: switches that did nothing are gone.
        for (const id of ['dev-push', 'dev-masque', 'dev-notif']) expect(btn(m.container, id), id).toBeNull();
        expect(s).not.toContain('MASQUE');
        const ap = btn(m.container, 'dev-autopromote')!;
        expect(ap.getAttribute('aria-checked')).toBe('true');
        await rig.click(ap);
        expect(btn(m.container, 'dev-autopromote')!.getAttribute('aria-checked')).toBe('true');
        expect(text(m.container)).toContain(t('settings.failed'));
        await rig.click(btn(m.container, 'dev-off'));
        expect(isDeveloperMode()).toBe(false);
        expect(text(m.container)).not.toContain('MASQUE');
    });

    it('the experimental gate is kept (automatic connect reads it), starts from the engine and is written back', async () => {
        setDeveloperMode(true);
        const writes: boolean[] = [];
        engine({
            diagnostics: async () => ({ version: 'x', mode: 'normal', posture: 'idle', routeCount: 0, bucket: '', experimentalFamiliesEnabled: true }),
            setExperimentalFamiliesEnabled: async (v) => {
                writes.push(Boolean(v));
            },
        });
        const m = await rig.mount(<SettingsPage {...settingsProps} subPage="advanced" onSubPageChange={() => {}} />);
        const sw = btn(m.container, 'dev-experimental')!;
        expect(sw).toBeTruthy();
        expect(sw.getAttribute('aria-checked')).toBe('true');
        expect(text(m.container)).toContain(t('settings.advanced.experimental.help'));
        await rig.click(sw);
        expect(writes).toEqual([false]);
        expect(btn(m.container, 'dev-experimental')!.getAttribute('aria-checked')).toBe('false');
        setDeveloperMode(false);
    });

    it('Automatic updates is not drawn at all with no update addresses', async () => {
        const m = await rig.mount(<SubscriptionsPanel t={t} />);
        expect(byAttr(m.container, 'data-subscriptions-panel')).toBeNull();
        expect(text(m.container)).toBe('');
    });

    it('an update address is one row: state, name, "Updated …", a check button and ⋯ with Remove (asked first)', async () => {
        const removed: string[] = [];
        engine({
            subscriptionList: async () => [
                { subscriptionId: 's1', publisherId: 'p', displayName: 'Pars Relays', profileTitle: '', lastRefreshBucket: '', lastRefreshOutcome: 'ok', lastGoodRefreshBucket: new Date(Date.now() - 2 * 3600_000).toISOString() },
            ],
            subscriptionRemove: async (id) => {
                removed.push(String(id));
            },
        });
        const m = await rig.mount(<SubscriptionsPanel t={t} />);
        expect(text(m.container)).toContain('Pars Relays');
        expect(text(m.container)).toContain('Updated');
        expect(btn(m.container, 'sub-refresh')).toBeTruthy();
        await rig.click(btn(m.container, 'sub-more'));
        await rig.click(btn(win.document.body, 'sub-remove'));
        expect(removed).toEqual([]);
        expect(text(m.container)).toContain('Stop updates from Pars Relays?');
        await rig.click(btn(m.container, 'sub-remove-confirm'));
        expect(removed).toEqual(['s1']);
    });

    it('My Daal address: nothing to show is no card at all', async () => {
        const m = await rig.mount(<CustodyPanel t={t} />);
        expect(byAttr(m.container, 'data-custody-panel')).toBeNull();
    });

    it('My Daal address: the address grouped, the protection as one badge, and a new address only after the checkbox', async () => {
        let rotated = 0;
        tauri.device_custody_level = () => 'os_keystore';
        tauri.device_custody_is_unlocked = () => true;
        tauri.recipient_identity_get = () => ({ address: 'daal1qm3n8v2kabcd', fingerprint_hex: '', created_at_unix: 1 });
        tauri.device_custody_history = () => [];
        tauri.device_custody_events = () => [];
        tauri.device_custody_rotate = () => {
            rotated++;
            return { address: 'daal1zzzz', fingerprint_hex: '', created_at_unix: 2 };
        };
        const m = await rig.mount(<CustodyPanel t={t} />);
        const s = text(m.container);
        expect(s).toContain('daal1 qm3n 8v2k abcd');
        expect(s).toContain(t('settings.custody.badge.os_keystore'));
        expect(s).not.toContain('UNLOCKED');
        // No history yet: no empty fold.
        expect(btn(m.container, 'custody-history')).toBeNull();
        await rig.click(btn(m.container, 'new-address'));
        const body = win.document.body;
        expect(text(body)).toContain(t('settings.custody.rotate.dialog.checkbox'));
        expect(btn(body, 'rotate-confirm')!.getAttribute('disabled')).not.toBeNull();
        const box = btn(body, 'rotate-understand')!;
        await React.act(async () => {
            box.checked = true;
            box.dispatchEvent(new FakeEvent('click'));
        });
        await rig.settle();
        expect(btn(body, 'rotate-confirm')!.getAttribute('disabled')).toBeNull();
        await rig.click(btn(body, 'rotate-confirm'));
        expect(rotated).toBe(1);
        expect(text(m.container)).toContain(t('settings.custody.rotated_toast'));
    });

    it('outcome and age helpers', () => {
        expect(outcomeState('')).toBe('none');
        expect(outcomeState('ok')).toBe('ok');
        expect(outcomeState('error: x')).toBe('bad');
        expect(updatedText(t, 'en', '')).toBe(t('subs.never'));
        expect(updatedText(t, 'en', '2026-01-01T10:00:00Z', Date.parse('2026-01-01T12:00:00Z'))).toContain('2 hours ago');
        expect(groupAddress('daal1qm3n8v2kxyz')).toBe('daal1 qm3n 8v2k xyz');
    });
});

describe('Status (C6)', () => {
    it('a summary of at most four rows, one button, one closed fold; no raw JSON', async () => {
        const m = await rig.mount(<StatusPage t={t} onBack={() => {}} />);
        const rows = all(m.container, (n) => n.nodeType === 1 && n.getAttribute('data-sum-row') !== null);
        expect(rows.length).toBeGreaterThan(0);
        expect(rows.length).toBeLessThanOrEqual(4);
        const s = text(m.container);
        expect(s).toContain(t('connection.connected'));
        expect(s).toContain('Pars Relays · Rescue 03');
        expect(s).toContain('1 of 2');
        expect(s).not.toContain('{');
        expect(s).not.toContain('Internet');
        expect(btn(m.container, 'export')).toBeTruthy();
        expect(btn(m.container, 'helper-fold')!.getAttribute('aria-expanded')).toBe('false');
        expect(btn(m.container, 'page-back')).toBeTruthy();
        // No engine words on the page while closed.
        for (const w of ['Bucket', 'Scheduler', 'Throughput']) expect(s, w).not.toContain(w);
    });

    it('the fold holds the numbers that mean something, with names not ids', async () => {
        const m = await rig.mount(<StatusPage t={t} />);
        await rig.click(btn(m.container, 'helper-fold'));
        const s = text(m.container);
        expect(s).toContain(t('status.acc.routes'));
        expect(s).toContain('Friend · May 6');
        expect(s).not.toContain('r2');
        expect(s).toContain('Valid 14 days');
        expect(s).not.toContain('not measured');
    });

    it('"Copy a report" always answers: copied, or could not', async () => {
        const writes: string[] = [];
        vi.stubGlobal('navigator', { clipboard: { writeText: async (s: string) => void writes.push(s) } });
        const m = await rig.mount(<StatusPage t={t} />);
        await rig.click(btn(m.container, 'export'));
        expect(writes).toEqual(['{"report":1}']);
        expect(text(m.container)).toContain(t('status.report.done'));
        vi.stubGlobal('navigator', { clipboard: { writeText: async () => Promise.reject(new Error('denied')) } });
        await rig.click(btn(m.container, 'export'));
        expect(text(m.container)).toContain(t('status.report.failed'));
    });

    it('No internet only when the browser says offline', async () => {
        vi.stubGlobal('navigator', { onLine: false });
        const m = await rig.mount(<StatusPage t={t} />);
        expect(text(m.container)).toContain(t('status.sum.no_internet'));
    });

    it('developer tools show the raw parts, the whole blob and the stubbed probe label', async () => {
        setDeveloperMode(true);
        const m = await rig.mount(<StatusPage t={t} />);
        const s = text(m.container);
        expect(s).toContain(t('settings.dev.title'));
        expect(s).toContain(t('status.tile.bucket'));
        // Throughput is null: no row.
        expect(s).not.toContain(t('status.tile.throughput'));
        await rig.click(btn(m.container, 'dev-raw'));
        expect(text(m.container)).toContain('"engine": "raw"');
        await rig.click(btn(m.container, 'dev-network'));
        expect(text(btn(m.container, 'run-probes')!)).toContain('(not built yet)');
    });

    it('rollup counts only measured ways', () => {
        const r = healthRollup([
            { routeId: 'a', label: 'A', pct: 90, severity: 'ok' },
            { routeId: 'b', label: 'B' },
        ]);
        expect(r).toMatchObject({ total: 2, measured: 1, ok: 1, avg: 90 });
        expect(healthRollup([]).avg).toBeNull();
    });

    // Field-test walk 2026-12-13: both relays off, every way timed out,
    // the engine forgave them all (nothing answered: the network, not the
    // ways) — and Status said "Ways that work 5 of 6", "Average health
    // 100%" under "Couldn't connect".
    const tried = (id: string, result: string) => ({ routeId: id, family: 'f', result, category: 'tcp_connect_timeout' });
    const sixRows = ['a', 'b', 'c', 'd', 'e', 'f'].map((id, i) => ({
        routeId: id,
        label: id.toUpperCase(),
        pct: i === 5 ? 20 : 100,
        severity: (i === 5 ? 'bad' : 'ok') as 'ok' | 'bad',
    }));
    const nothingAnswered = {
        state: 'failed' as const,
        mode: true,
        trying: '',
        index: 0,
        total: 6,
        tried: sixRows.map((r) => tried(r.routeId, 'not_carrying')),
        verdict: 'relay_unreachable',
        routeId: '',
    };

    it('a way the failed pass just tried does not "work", and no average is claimed', () => {
        const fail = failedNow(nothingAnswered);
        expect(healthRollup(sixRows)).toMatchObject({ ok: 5, avg: 87 });
        expect(healthRollup(sixRows, fail)).toMatchObject({ total: 6, measured: 6, ok: 0, bad: 6, avg: null });
        // Only ways that were TRIED and did not carry: a refused or
        // cancelled one did not fail.
        const some = failedNow({ tried: [tried('a', 'start_failed'), tried('b', 'refused'), tried('c', 'cancelled')] });
        expect([...some]).toEqual(['a']);
        expect(healthRollup(sixRows, some)).toMatchObject({ ok: 4, bad: 2, avg: null });
        expect(failedNow(undefined).size).toBe(0);
    });

    it('after a pass where nothing answered: 0 of 6, no average, each way "Couldn\'t connect"', async () => {
        engine({
            statusPagePayload: async () => ({
                connection: { state: 'error', mode: 'normal', auto: nothingAnswered },
                why: null,
                pointer: null,
                routeHealth: sixRows,
                rawDiagnosticsJson: '{}',
            }),
        });
        const m = await rig.mount(<StatusPage t={t} />);
        let s = text(m.container);
        expect(s).toContain(t('status.badge.failed'));
        expect(s).toContain(`${t('status.sum.ways')}0 of 6`);
        expect(s).not.toContain('5 of 6');
        await rig.click(btn(m.container, 'helper-fold'));
        s = text(m.container);
        expect(s).not.toContain(t('status.tile.avg_health'));
        expect(s).not.toContain('100%');
        expect(s).toContain(t('status.overall.bad'));
        const ways = all(m.container, (n) => n.nodeType === 1 && n.getAttribute('data-way-row') !== null);
        expect(ways.length).toBe(6);
        for (const w of ways) expect(text(w)).toContain(t('status.badge.failed'));
    });

    it('once connected again the stored health is what shows', async () => {
        engine({
            statusPagePayload: async () => ({
                connection: { state: 'connected', mode: 'normal', auto: { ...nothingAnswered, state: 'connected', routeId: 'a' } },
                why: null,
                pointer: null,
                routeHealth: sixRows,
                rawDiagnosticsJson: '{}',
            }),
        });
        const m = await rig.mount(<StatusPage t={t} />);
        expect(text(m.container)).toContain('5 of 6');
        await rig.click(btn(m.container, 'helper-fold'));
        expect(text(m.container)).toContain(t('status.tile.avg_health'));
    });
});

describe('Erase confirm (C5.4)', () => {
    it('the red Erase stays off until the word is typed; Cancel and Back close it; no PIN-screen question (decision 22)', async () => {
        let closed = 0;
        const m = await rig.mount(<PanicWipeDialog t={t} onClose={() => closed++} />);
        const body = win.document.body;
        // Floor 2, visible: "This cannot be undone." The title names the device.
        expect(text(body)).toContain(t('settings.panic_wipe.confirm.body'));
        expect(text(body)).toContain('This cannot be undone.');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).not.toBeNull();
        await rig.type(btn(body, 'erase-word'), 'eras');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).not.toBeNull();
        await rig.type(btn(body, 'erase-word'), 'Erase');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).toBeNull();
        expect(btn(body, 'erase-locked-q')).toBeNull();
        await rig.click(btn(body, 'erase-cancel'));
        expect(closed).toBe(1);
        await rig.back();
        expect(closed).toBe(2);
        await m.unmount();
    });

    it('a tap is not a hold: releasing at once erases nothing', async () => {
        let wiped = 0;
        engine({ panicWipe: async () => void wiped++ });
        await rig.mount(<PanicWipeDialog t={t} onClose={() => {}} />);
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        const hold = btn(body, 'erase-hold')!;
        await React.act(async () => {
            hold.dispatchEvent(new FakeEvent('pointerdown'));
            hold.dispatchEvent(new FakeEvent('pointerup'));
        });
        await rig.settle(8);
        expect(wiped).toBe(0);
    });

    it('Farsi asks for «پاک» and also accepts "erase"', async () => {
        const tf = (k: string) => translate('fa', k);
        await rig.mount(<PanicWipeDialog t={tf} onClose={() => {}} />);
        const body = win.document.body;
        expect(text(body)).toContain('پاک');
        expect(text(body)).not.toContain('erase را');
        await rig.type(btn(body, 'erase-word'), 'پاک');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).toBeNull();
        await rig.type(btn(body, 'erase-word'), 'پا');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).not.toBeNull();
        await rig.type(btn(body, 'erase-word'), 'erase');
        expect(btn(body, 'erase-hold')!.getAttribute('disabled')).toBeNull();
    });

    it('a full hold erases once, even when the caller re-renders with a new onClose', async () => {
        let wiped = 0;
        engine({ panicWipe: async () => void wiped++ });
        let bump: () => void = () => {};
        function Parent() {
            const [n, setN] = React.useState(0);
            bump = () => setN((x) => x + 1);
            return <PanicWipeDialog key="d" t={t} holdMs={60} onClose={() => void n} />;
        }
        await rig.mount(<Parent />);
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        await React.act(async () => {
            btn(body, 'erase-hold')!.dispatchEvent(new FakeEvent('pointerdown'));
        });
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 200));
        });
        for (let i = 0; i < 4; i++) {
            await React.act(async () => {
                bump();
                await new Promise((r) => setTimeout(r, 80));
            });
        }
        expect(wiped).toBe(1);
    });

    it('a failed erase says so and stays open; Try again asks again; success closes (UX-26)', async () => {
        let calls = 0;
        let fail = true;
        engine({
            panicWipe: async () => {
                calls++;
                if (fail) throw 'engine call returned -1';
            },
        });
        let closed = 0;
        await rig.mount(<PanicWipeDialog t={t} holdMs={60} onClose={() => closed++} />);
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        await React.act(async () => {
            btn(body, 'erase-hold')!.dispatchEvent(new FakeEvent('pointerdown'));
        });
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 400));
        });
        await rig.settle(4);
        expect(calls).toBe(1);
        expect(closed).toBe(0);
        expect(byAttr(body, 'data-testid', 'erase-failed')).toBeTruthy();
        expect(text(body)).toContain(t('settings.panic_wipe.failed'));
        expect(text(body)).toContain(t('settings.panic_wipe.failed_next'));
        expect(text(body)).not.toContain(t('settings.panic_wipe.erasing'));
        // The warning before the decision is not drawn once the erase was tried.
        expect(text(body)).not.toContain(t('settings.panic_wipe.confirm.body'));
        // The word field and the hold button are dead now: not drawn, so
        // "Try again" is the one way to retry.
        expect(btn(body, 'erase-word')).toBeNull();
        expect(btn(body, 'erase-hold')).toBeNull();
        fail = false;
        await rig.click(btn(body, 'erase-retry'));
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 400));
        });
        expect(calls).toBe(2);
        expect(closed).toBe(1);
    });

    it('after a failed erase, Close closes the sheet', async () => {
        engine({
            panicWipe: async () => {
                throw new Error('gone');
            },
        });
        let closed = 0;
        await rig.mount(<PanicWipeDialog t={t} holdMs={60} onClose={() => closed++} />);
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        await React.act(async () => {
            btn(body, 'erase-hold')!.dispatchEvent(new FakeEvent('pointerdown'));
        });
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 400));
        });
        await rig.click(btn(body, 'erase-failed-close'));
        expect(closed).toBe(1);
    });

    it('a computer says "this computer" in the title, and the same body', async () => {
        win.innerWidth = 1280;
        await rig.mount(<PanicWipeDialog t={t} onClose={() => {}} />);
        expect(text(win.document.body)).toContain(t('settings.panic_wipe.confirm.title_desktop'));
        expect(text(win.document.body)).toContain(t('settings.panic_wipe.confirm.body'));
    });
});

describe('Shells (C8, C9)', () => {
    it('phone: Home\'s Status lands on Settings → Status, Back returns to the Settings list', async () => {
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        expect(byAttr(m.container, 'data-page', 'connection')).toBeTruthy();
        await rig.click(btn(m.container, 'home-status'));
        expect(byAttr(m.container, 'data-status-page')).toBeTruthy();
        expect(btn(m.container, 'tab-settings')!.getAttribute('aria-selected')).toBe('true');
        await rig.back();
        expect(btn(m.container, 'status-row')).toBeTruthy();
        // The Files tab is named Files.
        expect(text(btn(m.container, 'tab-network')!)).toContain('Files');
    });

    it('desktop: four places at most, no Diagnostics item, no filled red button, a quiet erase row, nothing on the right while healthy', async () => {
        win.innerWidth = 1280;
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        const navItems = all(m.container, (n) => n.nodeType === 1 && /^nav-/.test(n.getAttribute('data-button') ?? ''));
        expect(navItems.map((n) => n.getAttribute('data-button'))).toEqual(['nav-connection', 'nav-network', 'nav-settings']);
        expect(btn(m.container, 'nav-status')).toBeNull();
        expect(text(m.container)).not.toContain('Engine healthy');
        expect(text(m.container)).not.toContain('Main');
        const erase = btn(m.container, 'erase')!;
        expect(erase.style.background).toBe('transparent');
        expect(text(erase)).toContain(t('nav.erase'));
        await rig.click(erase);
        expect(byAttr(win.document.body, 'data-panic-dialog')).toBeTruthy();
    });

    it('WIPE-AFTER-CARD: after an erase that finished, the phone lands on Home, not on Settings', async () => {
        let wiped = 0;
        engine({ panicWipe: async () => void wiped++ });
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.click(btn(m.container, 'tab-settings'));
        await rig.click(btn(m.container, 'erase'));
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        await React.act(async () => {
            btn(body, 'erase-hold')!.dispatchEvent(new FakeEvent('pointerdown'));
        });
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 5600));
        });
        await rig.settle(4);
        expect(wiped).toBe(1);
        expect(byAttr(body, 'data-panic-dialog')).toBeNull();
        expect(byAttr(m.container, 'data-page', 'connection')).toBeTruthy();
        expect(btn(m.container, 'tab-connection')!.getAttribute('aria-selected')).toBe('true');
    }, 10000);

    it('WIPE-AFTER-CARD on a computer: an erase from the sidebar over Home, with a poll caught in the restart, leaves no red card', async () => {
        win.innerWidth = 1280;
        let ready = true;
        tauri['engine_status'] = () => ({ engine_ready: ready, engine_error: ready ? null : 'the engine was wiped', publisher_store_ready: true });
        let custodyProbes = 0;
        tauri['publisher_custody_status'] = () => ({ ok: true, level: 'hardware', n: ++custodyProbes });
        const { rememberHealth, rememberedHealth } = await import('../publisher/relayHealth');
        const { fetchCustodyStatus } = await import('../publisher/CustodyGate');
        const { setKeptCheck, keptCheck } = await import('../lib/backupCheck');
        // What the page remembers of the state that is about to be wiped.
        rememberHealth({ operator_id: 1, checked_at_unix: 5 } as unknown as Parameters<typeof rememberHealth>[0]);
        await fetchCustodyStatus();
        setKeptCheck({ fileKey: 'f' } as unknown as Parameters<typeof setKeptCheck>[0]);
        engine({
            panicWipe: async () => {
                // The engine is down for its restart; Home's poll lands
                // in that window and the status it asks says "not ready".
                ready = false;
                await React.act(async () => homeHook.report('engine_unavailable: the engine was wiped'));
                await rig.settle(2);
                ready = true;
            },
        });
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.settle(2);
        expect(byAttr(m.container, 'data-page', 'connection')!.getAttribute('data-start-problem')).toBe('no');
        const mountsBefore = homeHook.mounts;
        await rig.click(btn(m.container, 'erase'));
        const body = win.document.body;
        await rig.type(btn(body, 'erase-word'), 'erase');
        await React.act(async () => {
            btn(body, 'erase-hold')!.dispatchEvent(new FakeEvent('pointerdown'));
        });
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 5600));
        });
        await rig.settle(4);
        expect(byAttr(body, 'data-panic-dialog')).toBeNull();
        expect(homeHook.mounts).toBeGreaterThan(mountsBefore);
        expect(byAttr(m.container, 'data-page', 'connection')!.getAttribute('data-start-problem')).toBe('no');
        // Nothing the page remembered of the wiped state is left.
        expect(rememberedHealth(1)).toBeNull();
        expect(keptCheck()).toBeNull();
        await fetchCustodyStatus();
        expect(custodyProbes).toBe(2);
    }, 10000);

    it('a cancelled erase leaves the person where they were', async () => {
        engine();
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.click(btn(m.container, 'tab-settings'));
        await rig.click(btn(m.container, 'erase'));
        await rig.click(btn(win.document.body, 'erase-cancel'));
        expect(byAttr(m.container, 'data-page', 'connection')).toBeNull();
        expect(btn(m.container, 'tab-settings')!.getAttribute('aria-selected')).toBe('true');
    });

    it('desktop: when the engine stops answering, one warning in the sidebar opens Status; Ctrl+3 picks the third place', async () => {
        win.innerWidth = 1280;
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy={false} appVersion="0.9.0" />);
        const warning = btn(m.container, 'engine-warning')!;
        expect(text(warning)).toContain(t('engine.degraded'));
        // Between the places and the foot, inside the sidebar.
        const aside = all(m.container, (n) => n.nodeType === 1 && n.tagName?.toLowerCase() === 'aside')[0];
        expect(all(aside, (n) => n === warning)).toHaveLength(1);
        await rig.click(warning);
        expect(byAttr(m.container, 'data-status-page')).toBeTruthy();
        await rig.click(btn(m.container, 'nav-connection'));
        expect(byAttr(m.container, 'data-page', 'connection')).toBeTruthy();
        await React.act(async () => {
            const e = new FakeEvent('keydown') as FakeEvent & { key: string; ctrlKey: boolean };
            e.key = '3';
            e.ctrlKey = true;
            win.fire(e, false, win);
        });
        await rig.settle();
        expect(btn(m.container, 'status-row')).toBeTruthy();
    });

    it('desktop (layout B): no strip on top; the name and mark in the sidebar; icons with a size; a dot on Connection says the state', async () => {
        win.innerWidth = 1280;
        let state = 'disconnected';
        engine({ connectionSummary: async () => ({ state, mode: 'normal', connectedSinceUnixMs: 1 }) });
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.settle(2);
        // The old title strip is gone.
        expect(btn(m.container, 'title-connection')).toBeNull();
        expect(btn(m.container, 'title-engine')).toBeNull();
        expect(btn(m.container, 'engine-warning')).toBeNull();
        const aside = all(m.container, (n) => n.nodeType === 1 && n.tagName?.toLowerCase() === 'aside')[0];
        expect(text(aside)).toContain(t('app.title'));
        expect(all(aside, (n) => n.nodeType === 1 && n.tagName?.toLowerCase() === 'img')).toHaveLength(1);
        // Every place's icon has its own size (WebKitGTK drew bare ones as nothing).
        for (const id of ['nav-connection', 'nav-network', 'nav-settings']) {
            const svg = all(btn(m.container, id)!, (n) => n.nodeType === 1 && n.tagName?.toLowerCase() === 'svg')[0];
            expect(svg.getAttribute('width')).toBe('20');
            expect(svg.getAttribute('height')).toBe('20');
        }
        const dot = () => byAttr(btn(m.container, 'nav-connection')!, 'data-dot');
        expect(dot()!.getAttribute('data-dot')).toBe('none');
        expect(dot()!.getAttribute('aria-label')).toBe(t('connection.disconnected'));
        // Only Connection carries it.
        expect(byAttr(btn(m.container, 'nav-network')!, 'data-dot')).toBeNull();
        state = 'connecting';
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 2100));
        });
        await rig.settle();
        expect(dot()!.getAttribute('data-dot')).toBe('gold');
        expect(dot()!.getAttribute('title')).toBe(t('status.badge.connecting'));
        state = 'connected';
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 2100));
        });
        await rig.settle();
        expect(dot()!.getAttribute('data-dot')).toBe('good');
        expect(dot()!.getAttribute('aria-label')).toBe(t('connection.connected'));
        // The erase row is still there, quieter: 12 px.
        expect(btn(m.container, 'erase')!.style.fontSize).toBe('12px');
    }, 10000);

    it('tablet keeps its strip: "Connected · time", "Connecting…", and the engine warning', async () => {
        win.innerWidth = 900;
        let state = 'connected';
        engine({ connectionSummary: async () => ({ state, mode: 'normal', connectedSinceUnixMs: Date.now() - 3_723_000 }) });
        const m = await rig.mount(<TabletShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy={false} appVersion="0.9.0" />);
        await rig.settle(2);
        const badge = () => btn(m.container, 'title-connection')!;
        expect(text(badge())).toContain(t('connection.connected'));
        expect(text(badge())).toMatch(/ · 01:02:0\d/);
        expect(text(btn(m.container, 'title-engine')!)).toContain(t('engine.degraded'));
        state = 'connecting';
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 2100));
        });
        await rig.settle();
        expect(text(badge())).toContain(t('status.badge.connecting'));
    }, 10000);

    it('desktop: the Status page leaves the test-mode marker to the sidebar (no second one)', async () => {
        win.innerWidth = 1280;
        engine({
            fieldTestStatus: async () => ({ compiled: true, on: true, until: '2027-02-10', queued: 0, sent: 0, lastSent: '', lastTry: '' }),
        });
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.settle(2);
        await rig.click(btn(m.container, 'nav-settings'));
        await rig.click(btn(m.container, 'status-row'));
        await rig.settle(2);
        expect(byAttr(m.container, 'data-status-page')).toBeTruthy();
        expect(all(m.container, (n) => n.nodeType === 1 && n.getAttribute('data-fieldtest-marker') !== null)).toHaveLength(1);
    });

    it('desktop: test mode puts its marker in the sidebar, under the name, on every page', async () => {
        win.innerWidth = 1280;
        engine({
            fieldTestStatus: async () => ({ compiled: true, on: true, until: '2027-02-10', queued: 0, sent: 0, lastSent: '', lastTry: '' }),
        });
        const m = await rig.mount(<DesktopShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.settle(2);
        await rig.click(btn(m.container, 'nav-settings'));
        const aside = all(m.container, (n) => n.nodeType === 1 && n.tagName?.toLowerCase() === 'aside')[0];
        const marker = byAttr(aside, 'data-fieldtest-marker');
        expect(marker?.textContent).toContain('Test mode until');
    });

    it('a file opened with Daal while the person is in Settings waits: "Open" brings them to Home', async () => {
        const { _resetOpenedFile } = await import('../recipient/openedFile');
        _resetOpenedFile();
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.click(btn(m.container, 'tab-settings'));
        expect(byAttr(m.container, 'data-page', 'connection')).toBeNull();
        expect(events['daal://opened-file']).toBeTruthy();
        await React.act(async () => events['daal://opened-file']({ payload: { path: '/staged/x.sbpx' } }));
        await rig.settle();
        // Not pulled away: Settings stays, and a toast offers the file.
        expect(byAttr(m.container, 'data-page', 'connection')).toBeNull();
        expect(btn(m.container, 'status-row')).toBeTruthy();
        expect(text(win.document.body)).toContain('A file is waiting to be added.');
        await rig.click(btn(win.document.body, 'opened-file-open'));
        expect(byAttr(m.container, 'data-page', 'connection')).toBeTruthy();
    });

    it('an opened file never unmounts what is on the Publisher tab (a relay being built, words on screen)', async () => {
        const { _resetOpenedFile, _deliverOpenedFile } = await import('../recipient/openedFile');
        _resetOpenedFile();
        localStorage.setItem('daal.d2.publisher.enabled', '1');
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        const tab = btn(m.container, 'tab-publisher');
        expect(tab).toBeTruthy();
        await rig.click(tab);
        expect(byAttr(m.container, 'data-page', 'publisher')).toBeTruthy();
        await React.act(async () => _deliverOpenedFile('/staged/y.sbp'));
        await rig.settle();
        expect(byAttr(m.container, 'data-page', 'publisher')).toBeTruthy();
        expect(btn(win.document.body, 'opened-file-open')).toBeTruthy();
        localStorage.removeItem('daal.d2.publisher.enabled');
    });

    it('a file Daal was launched with goes to Home at once', async () => {
        const { _resetOpenedFile, _deliverOpenedFile } = await import('../recipient/openedFile');
        _resetOpenedFile();
        const m = await rig.mount(<MobileShell t={t} locale="en" onLocaleChange={() => {}} engineHealthy appVersion="0.9.0" />);
        await rig.click(btn(m.container, 'tab-settings'));
        await React.act(async () => _deliverOpenedFile('/staged/z.sbp', 'launch'));
        await rig.settle();
        expect(byAttr(m.container, 'data-page', 'connection')).toBeTruthy();
    });

    it('elapsed time reads hh:mm:ss', () => {
        expect(formatElapsed(0, 3723_000)).toBe('01:02:03');
        expect(formatElapsed(null, 5)).toBe('00:00:00');
    });
});
