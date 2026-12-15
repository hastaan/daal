// Test mode on the person's screens (specs/field-test-v1.md §10.1,
// §10.2): the status read strictly, the marker with a date in the
// reader's calendar, the queue line, the sealed "Copy a report"; then
// Status and Home mounted in the mini DOM, off (the DOM of today) and on.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { AutoStatus, ConnectionSummary, D2Contract, FieldTestStatus, RouteDisplayRow } from '../contract/D2Contract';
import type { Scenario } from '../harness/scenarios';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));
let fake: unknown = null;
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));
vi.mock('../lib/bridge', async (orig) => ({
    ...(await orig<typeof import('../lib/bridge')>()),
    isAndroid: () => false,
}));

const React = await import('react');
const { translate } = await import('./i18n');
const { formatDate, formatTime } = await import('./format');
const {
    FIELD_TEST_OFF,
    NOT_COMPILED,
    copySealedReport,
    markerText,
    parseFieldTestReport,
    parseFieldTestStatus,
    queueText,
    untilDay,
    useFieldTestStatus,
    withReportLabel,
} = await import('./fieldTest');
const { HarnessContract, HARNESS_FIELD_TEST_ARMOR } = await import('../backends/harness');
const { default: StatusPage } = await import('../d2pages/StatusPage');
const { default: ConnectionPage } = await import('../d2pages/ConnectionPage');
const { setPinnedRoute } = await import('./autoConnect');

const t = (k: string) => translate('en', k);
const tFa = (k: string) => translate('fa', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);

const ON: FieldTestStatus = { compiled: true, on: true, until: '2027-02-10', queued: 2, sent: 5, lastSent: '2026-12-13T09:00:00Z', lastTry: 'ok' };

describe('the engine status, read strictly', () => {
    it('on only when compiled and on, both said in so many words', () => {
        const raw = { compiled: true, on: true, until: '2027-02-10', queued: 3, sent: 1, last_sent: '2026-12-13T09:00:00Z', last_try: 'ok', build: 'x' };
        expect(parseFieldTestStatus(JSON.stringify(raw))).toEqual({
            compiled: true,
            on: true,
            until: '2027-02-10',
            queued: 3,
            sent: 1,
            lastSent: '2026-12-13T09:00:00Z',
            lastTry: 'ok',
        });
        expect(parseFieldTestStatus({ compiled: false, on: false })).toEqual(NOT_COMPILED);
        expect(NOT_COMPILED.on).toBe(false);
        expect(parseFieldTestStatus({ compiled: true, on: false, until: '' })).toEqual(FIELD_TEST_OFF);
        expect(parseFieldTestStatus({ compiled: false, on: true })).toEqual(NOT_COMPILED);
        expect(parseFieldTestStatus({ compiled: true, on: 'true' })).toEqual(FIELD_TEST_OFF);
        expect(parseFieldTestStatus('not json')).toEqual(FIELD_TEST_OFF);
        expect(parseFieldTestStatus(null)).toEqual(FIELD_TEST_OFF);
        expect(parseFieldTestStatus('[]')).toEqual(FIELD_TEST_OFF);
    });
    it('odd values are dropped, never shown', () => {
        const st = parseFieldTestStatus({ compiled: true, on: true, until: '10/02/2027', queued: -1, sent: 1.5, last_sent: 'soon', last_try: 'maybe' });
        expect(st).toEqual({ compiled: true, on: true, until: '', queued: 0, sent: 0, lastSent: '', lastTry: '' });
    });
});

describe('the report answer', () => {
    it('armor is taken; refusals and anything that is not armor are refusals', () => {
        expect(parseFieldTestReport('{"queued":true,"armor":"abc\\ndef","chunks":1}')).toEqual({
            kind: 'armor',
            armor: 'abc\ndef',
            chunks: 1,
            queued: true,
        });
        expect(parseFieldTestReport('{"refused":"busy"}')).toEqual({ kind: 'refused', reason: 'busy' });
        expect(parseFieldTestReport('{"armor":""}')).toEqual({ kind: 'refused', reason: 'error' });
        expect(parseFieldTestReport('{"armor":"{\\"report\\":1}"}')).toEqual({ kind: 'refused', reason: 'error' });
        expect(parseFieldTestReport('garbage')).toEqual({ kind: 'refused', reason: 'error' });
    });
});

describe('the marker and the queue line', () => {
    it('"Test mode until" a date in the reader\'s calendar', () => {
        expect(untilDay('2027-02-10')?.getDate()).toBe(10);
        expect(untilDay('2027-02-30')).toBeNull();
        const en = markerText(t, 'en', ON);
        expect(en.startsWith('Test mode until ')).toBe(true);
        expect(en).toContain('10 Feb 2027');
        const fa = markerText(tFa, 'fa', ON);
        expect(fa.startsWith('حالت تست تا ')).toBe(true);
        // Persian calendar, Persian digits: 10 Feb 2027 is 21 Bahman 1405.
        expect(fa).toContain('بهمن');
        expect(fa).toMatch(/[۰-۹]/);
        expect(fa).not.toMatch(/[0-9]/);
        expect(fa).not.toContain('{date}');
    });
    it('the queue: how many wait, and when one was last sent', () => {
        const line = queueText(t, 'en', ON);
        expect(line.startsWith('2 waiting, last sent ')).toBe(true);
        expect(line).toContain('2026');
        // last_sent is the start of a UTC hour (the ABI never gives the
        // minute): the line shows that hour as a window, not as an exact
        // time. Built from the same formatters so the runner's TZ (a
        // half-hour one included) does not matter.
        const start = new Date('2026-12-13T09:00:00Z');
        const end = new Date('2026-12-13T10:00:00Z');
        expect(line).toBe(`2 waiting, last sent ${formatDate('en', start, 'dayTime')}–${formatTime('en', end)}`);
        const faSent = queueText(tFa, 'fa', ON);
        expect(faSent).toContain(`${formatDate('fa', start, 'dayTime')} تا ${formatTime('fa', end)}`);
        expect(faSent).not.toContain('–');
        expect(faSent).not.toMatch(/[0-9{}]/);
        // Garbage that slipped past the parser is "none sent", never NaN.
        expect(queueText(t, 'en', { ...ON, lastSent: 'not a time' })).toBe('2 waiting, none sent yet');
        expect(queueText(t, 'en', { ...ON, lastSent: '' })).toBe('2 waiting, none sent yet');
        const fa = queueText(tFa, 'fa', { ...ON, queued: 3, lastSent: '' });
        expect(fa).toContain('۳');
        expect(fa).not.toMatch(/[0-9{}]/);
        // Nothing waiting is its own sentence, never "0 waiting".
        expect(queueText(t, 'en', { ...ON, queued: 0 })).toMatch(/^None waiting, last sent /);
        expect(queueText(t, 'en', { ...ON, queued: 0, lastSent: '' })).toBe('None waiting, none sent yet');
        const faZero = queueText(tFa, 'fa', { ...ON, queued: 0, lastSent: '' });
        expect(faZero).toBe('گزارشی در صف نیست و هنوز چیزی فرستاده نشده');
        expect(faZero).not.toContain('۰');
    });
    it('the sheet label is swapped only while on', () => {
        expect(withReportLabel(t, false, 'conn.recovery.report')).toBe(t);
        const tt = withReportLabel(t, true, 'conn.recovery.report');
        expect(tt('conn.recovery.report')).toBe('Copy a report only the publisher can read');
        expect(tt('conn.recovery.title')).toBe(t('conn.recovery.title'));
    });
});

describe('the harness and the sealed copy', () => {
    it('off unless asked; its armor is neutral text', async () => {
        const off = new HarnessContract({ stepMs: 1 });
        expect(await off.fieldTestStatus()).toEqual(FIELD_TEST_OFF);
        expect(await off.fieldTestReport()).toEqual({ kind: 'refused', reason: 'off' });
        const on = new HarnessContract({ stepMs: 1, fieldTest: true });
        expect((await on.fieldTestStatus()).on).toBe(true);
        expect(HARNESS_FIELD_TEST_ARMOR.startsWith('{')).toBe(false);
        expect(HARNESS_FIELD_TEST_ARMOR.toLowerCase()).not.toContain('daal');
        expect(HARNESS_FIELD_TEST_ARMOR).toMatch(/^[a-z2-7\n]+$/);
    });
    it('copies the armor; a refusal, a missing command or a clipboard that says no is "failed"', async () => {
        const writes: string[] = [];
        const write = async (s: string) => void writes.push(s);
        const on = new HarnessContract({ stepMs: 1, fieldTest: true });
        expect(await copySealedReport(on, write)).toBe('done');
        expect(writes).toEqual([HARNESS_FIELD_TEST_ARMOR]);
        expect(await copySealedReport(new HarnessContract({ stepMs: 1 }), write)).toBe('failed');
        expect(await copySealedReport({} as D2Contract, write)).toBe('failed');
        expect(await copySealedReport(on, async () => Promise.reject(new Error('no')))).toBe('failed');
        const throws = { fieldTestReport: async () => Promise.reject(new Error('x')) } as unknown as D2Contract;
        expect(await copySealedReport(throws, write)).toBe('failed');
        expect(writes).toHaveLength(1);
    });
});

// ---- the pages, mounted --------------------------------------------------

let rig: Rig;
const store = new Map<string, string>();
beforeAll(() => {
    rig = createRig();
    const ls = {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, String(v)),
        removeItem: (k: string) => void store.delete(k),
        clear: () => store.clear(),
    };
    for (const g of [globalThis, rig.win] as unknown as Record<string, unknown>[]) {
        g.localStorage = ls;
        g.sessionStorage = ls;
    }
});
let writes: string[] = [];
beforeEach(() => {
    store.clear();
    store.set('daal.locale_pref', 'en');
    setPinnedRoute(null);
    writes = [];
    vi.stubGlobal('navigator', { userAgent: 'node', language: 'en', onLine: true, clipboard: { writeText: async (s: string) => void writes.push(s) } });
});
afterEach(async () => {
    await rig.unmountAll();
    vi.unstubAllGlobals();
});

/** The DOM as text: tags, attributes, styles and text, in order. */
function dump(n: FakeNode): string {
    if (n.nodeType === 3) return String(n.nodeValue ?? '');
    const attrs = [...n.attributes.entries()].map(([k, v]) => `${k}=${JSON.stringify(v)}`).join(' ');
    const style = Object.entries(n.style)
        .filter(([, v]) => typeof v !== 'function')
        .map(([k, v]) => `${k}:${String(v)}`)
        .join(';');
    return `<${n.nodeName} ${attrs} {${style}}>${n.childNodes.map(dump).join('')}</${n.nodeName}>`;
}

function statusEngine(ft?: () => Promise<FieldTestStatus>) {
    const e: Record<string, unknown> = {
        statusPagePayload: async () => ({
            connection: { state: 'connected', mode: 'normal', activeRoute: { routeId: 'r1', publisherName: 'Pars Relays', routeNickname: 'Rescue 03' } },
            why: null,
            pointer: { havePersisted: true, validForDays: 14 },
            routeHealth: [{ routeId: 'r1', label: 'Pars · Rescue 03', pct: 96, severity: 'ok' }],
            rawDiagnosticsJson: '{"engine":"raw"}',
        }),
        exportDiagnostics: async () => '{"report":1}',
        fieldTestReport: async () => ({ kind: 'armor', armor: HARNESS_FIELD_TEST_ARMOR, chunks: 1, queued: true }),
    };
    if (ft) e.fieldTestStatus = ft;
    fake = e;
    return e;
}

async function mountStatus() {
    const m = await rig.mount(React.createElement(StatusPage, { t, locale: 'en', onBack: () => {} }));
    await rig.settle(4);
    return m.container;
}

describe('Status in test mode', () => {
    it('off: the same DOM as a build without test mode, and the plain report', async () => {
        statusEngine();
        const today = dump(await mountStatus());
        await rig.unmountAll();
        statusEngine(async () => FIELD_TEST_OFF);
        const page = await mountStatus();
        expect(dump(page)).toBe(today);
        await rig.click(btn(page, 'helper-fold'));
        const folded = dump(page);
        await rig.unmountAll();
        statusEngine();
        const todayOpen = await mountStatus();
        await rig.click(btn(todayOpen, 'helper-fold'));
        expect(dump(todayOpen)).toBe(folded);
        // A status call that fails is off as well, and copies the plain report.
        await rig.unmountAll();
        statusEngine(async () => Promise.reject(new Error('no engine')));
        const failed = await mountStatus();
        expect(dump(failed)).toBe(today);
        expect(byAttr(failed, 'data-fieldtest-marker')).toBeNull();
        await rig.click(btn(failed, 'export'));
        expect(writes).toEqual(['{"report":1}']);
    });

    it('on: the marker, the button that says who can read it, the sealed copy, the queue line', async () => {
        statusEngine(async () => ON);
        const page = await mountStatus();
        const marker = byAttr(page, 'data-fieldtest-marker');
        expect(marker?.textContent).toContain('Test mode until');
        expect(marker?.textContent).toContain('10 Feb 2027');
        // In the header.
        expect(byAttr(byAttr(page, 'data-page-header')!, 'data-fieldtest-marker')).toBeTruthy();
        const exp = btn(page, 'export')!;
        expect(exp.textContent).toBe(t('ft.report'));
        await rig.click(exp);
        expect(writes).toEqual([HARNESS_FIELD_TEST_ARMOR]);
        expect(writes[0].startsWith('{')).toBe(false);
        expect(writes[0].toLowerCase()).not.toContain('daal');
        expect(page.textContent).toContain(t('status.report.done'));
        // The button itself says so too (FT walk, finding f): the toast
        // alone went unseen on the phone.
        expect(btn(page, 'export')!.textContent).toBe(t('ui.copied'));
        await rig.click(btn(page, 'helper-fold'));
        expect(byAttr(page, 'data-fieldtest-queue')?.textContent).toMatch(/^2 waiting, last sent /);
    });

    it('on, a refusal: "Could not copy", and never the plain diagnostics', async () => {
        const e = statusEngine(async () => ({ ...ON, lastSent: '' }));
        e.fieldTestReport = async () => ({ kind: 'refused', reason: 'busy' });
        const page = await mountStatus();
        await rig.click(btn(page, 'export'));
        expect(writes).toEqual([]);
        expect(page.textContent).toContain(t('status.report.failed'));
        // Not copied: the button keeps its own words.
        expect(btn(page, 'export')!.textContent).toBe(t('ft.report'));
        await rig.click(btn(page, 'helper-fold'));
        expect(byAttr(page, 'data-fieldtest-queue')?.textContent).toBe('2 waiting, none sent yet');
    });
});

describe('asking the engine', () => {
    function Probe({ c }: { c: D2Contract }) {
        const st = useFieldTestStatus(c, 5);
        return React.createElement('i', { 'data-on': String(st.on) });
    }
    it('a build without the field test is asked once; one with it is asked again', async () => {
        let asked = 0;
        const none = { fieldTestStatus: async () => (asked++, NOT_COMPILED) } as unknown as D2Contract;
        await rig.mount(React.createElement(Probe, { c: none }));
        await rig.settle(10);
        expect(asked).toBe(1);
        let polls = 0;
        const off = { fieldTestStatus: async () => (polls++, FIELD_TEST_OFF) } as unknown as D2Contract;
        const m = await rig.mount(React.createElement(Probe, { c: off }));
        await rig.settle(10);
        expect(polls).toBeGreaterThan(1);
        expect(byAttr(m.container, 'data-on')?.getAttribute('data-on')).toBe('false');
    });
});

// Home: the harness backend, as connectionPage.page.test.tsx drives it.
function route(id: string): RouteDisplayRow {
    return {
        routeId: id,
        publisherId: 'b7e1',
        publisherName: 'Test',
        routeNickname: id,
        trustClass: 'trusted',
        family: 'vless-reality',
        familyMaturity: 'stable',
        inCooldown: false,
    } as RouteDisplayRow;
}
const IDLE: AutoStatus = { state: 'idle', mode: false, trying: '', index: 0, total: 0, tried: [], verdict: '', routeId: '' };
const ROUTES = [route('r1'), route('r2')];
const scenario = {
    id: 't',
    title: 't',
    screen: 'home',
    connection: { state: 'disconnected', mode: 'normal', auto: IDLE },
    availableRoutes: ROUTES,
} as unknown as Scenario;

function home(fieldTest: boolean | 'absent') {
    const h = new HarnessContract({ stepMs: 1, scenario, fieldTest: fieldTest === true });
    const c = h as unknown as Record<string, unknown>;
    const summary = { ...(scenario.connection as ConnectionSummary) };
    c.connectionSummary = async () => summary;
    c.routesStrict = async () => ROUTES;
    // A pinned way whose connect the host refuses: the recovery sheet.
    c.connect = vi.fn(async () => Promise.reject(new Error('refused')));
    c.exportDiagnostics = async () => '{"report":1}';
    if (fieldTest === 'absent') {
        c.fieldTestStatus = undefined;
        c.fieldTestReport = undefined;
    }
    fake = h;
    return h;
}

async function mountHome() {
    const m = await rig.mount(React.createElement(ConnectionPage, { t, onNavigate: () => {} }));
    await rig.settle(4);
    return m.container;
}

async function openRecovery(page: FakeNode) {
    await rig.click(btn(page, 'bird'));
    await rig.settle(4);
    return btn(rig.win.document.body, 'report');
}

describe('Home in test mode', () => {
    it('off: the same DOM as a build without test mode; the sheet copies the plain report', async () => {
        setPinnedRoute('r1');
        home('absent');
        const today = dump(await mountHome());
        await rig.unmountAll();
        home(false);
        const page = await mountHome();
        expect(dump(page)).toBe(today);
        expect(byAttr(page, 'data-fieldtest-marker')).toBeNull();
        const item = await openRecovery(page);
        expect(item?.textContent).toBe(t('conn.recovery.report'));
        await rig.click(item);
        expect(writes).toEqual(['{"report":1}']);
    });

    it('on: the marker in the top line; the sheet item says who can read it and copies the armor', async () => {
        setPinnedRoute('r1');
        home(true);
        const page = await mountHome();
        const marker = byAttr(page, 'data-fieldtest-marker');
        expect(marker?.textContent).toContain('Test mode until');
        expect(marker?.textContent).toContain('10 Feb 2027');
        // The top line: the marker sits beside the ⋯ menu.
        const top = marker!.parentNode!;
        expect(all(top, (n) => n.getAttribute?.('data-button') === 'home-more')).toHaveLength(1);
        const item = await openRecovery(page);
        expect(item?.textContent).toBe(t('ft.report'));
        await rig.click(item);
        expect(writes).toEqual([HARNESS_FIELD_TEST_ARMOR]);
        expect(rig.win.document.body.textContent).toContain(t('conn.export_copied'));
    });
});
