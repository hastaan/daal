// Wave 8, lane C: the walk of 2026-12-12 on relay-v1.7.1.
//
//   C1 COMPARE-ALWAYS-DIFFERS: "Compare the list with the relay" said the
//      lists differ every time, with a green tick.
//   C2 PERSON-READY-AFTER-CHANGE: after an address change the sheet said
//      a person needs a new file; their row still said "Ready".
//   C3 HELP-CHOOSE-BLIND: "Help me choose" said it found no failed
//      connection while the health card said the address does not answer.
//   C4 BOUND-UNUSED-FIP: the old address a switch left kept billing and
//      the relay page offered no way to give it back.
//   C5 "Write this address down." under two addresses.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { ArtifactInfo, KeptAddressSummary, RecipientSummary, RelayHealth, RotationRecommendation } from './wizardCommands';
import srcEn from '../../../client-shared/i18n/d2-extra.en.json';
import srcFa from '../../../client-shared/i18n/d2-extra.fa.json';

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        const h = handlers[cmd];
        if (!h) throw `E_NOT_BUILT: ${cmd} is not mocked`;
        return h(args);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({
    listen: () => Promise.resolve(() => {}),
}));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    handlers = {};
});

const { translate } = await import('../lib/i18n');
const { DensityProvider } = await import('../design/DensityProvider');
const { compareLine } = await import('./rosterCompare');
const { ActionController, ActionToast } = await import('./useAction');
const { PeopleSection, joinPeople, personStateOf } = await import('./PeopleSection');
const { adviceFromHealth, adviceView } = await import('./adviceText');
const { RotationAdvice } = await import('./RotationAdvice');
const { RelayKeptCard } = await import('./RelayKeptCard');
const { writeDownKey } = await import('./RelayListPage');
const en = (k: string) => translate('en', k);
const EN = srcEn as Record<string, string>;
const FA = srcFa as Record<string, string>;
const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const btn = (id: string) => byAttr(body(), 'data-button', id);
const noop = () => {};

function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}

// ---- C1 --------------------------------------------------------------------

describe('C1: compare the list with the relay', () => {
    it('the walk: one person here, the person and the everyone-file user on the relay: the lists match', () => {
        const c = compareLine(en, { only_here: [], only_relay: [], removed_on_relay: [], everyone_on_relay: true });
        expect(c).toEqual({ kind: 'ok', message: en('pub.details.compare.same') });
    });

    it('a real difference is counted and is never a success', () => {
        const c = compareLine(en, { only_here: ['r2'], only_relay: ['r3', 'r9'], removed_on_relay: ['r3'], everyone_on_relay: true });
        expect(c.kind).toBe('warn');
        expect(c.message).toBe(en('pub.details.compare.differ').replace('{onlyLocal}', '1').replace('{onlyRemote}', '2'));
    });

    it('a warn outcome is amber and stays; never the green tick', async () => {
        const ctl = new ActionController(() => ({ message: 'x', detail: '' }));
        const r = await ctl.run('details:compare', async () => compareLine(en, { only_here: ['r2'], only_relay: [], removed_on_relay: [], everyone_on_relay: false }), {
            warn: (c) => (c.kind === 'warn' ? c.message : null),
            ok: (c) => c.message,
            fail: 'no',
        });
        expect(r.ok).toBe(true);
        const o = ctl.getState().outcome!;
        expect(o.kind).toBe('warn');
        const html = renderToStaticMarkup(<ActionToast t={en} outcome={o} onDismiss={noop} />);
        expect(html).toContain('data-toast="warn"');
        expect(html).toContain('data-state="warn"');
        expect(html).not.toContain('data-toast="good"');
        // The same lists: the ordinary success.
        await ctl.run('details:compare', async () => compareLine(en, { only_here: [], only_relay: [], removed_on_relay: [], everyone_on_relay: true }), {
            warn: (c) => (c.kind === 'warn' ? c.message : null),
            ok: (c) => c.message,
            fail: 'no',
        });
        expect(ctl.getState().outcome?.kind).toBe('ok');
    });
});

// ---- C2 --------------------------------------------------------------------

function person(id: number, over: Partial<RecipientSummary> = {}): RecipientSummary {
    return {
        id,
        name: `r${id}`,
        display_name: `Person ${id}`,
        address_str: `daal1qqqq${id}`,
        fingerprint_hex: 'ab',
        provisioned_at_unix: 1,
        revoked_at_unix: 0,
        sbpx_path: `/stage/1.r${id}.sbpx`,
        ...over,
    };
}
function file(id: number): ArtifactInfo {
    return {
        kind: 'sbpx',
        path: `/stage/1.r${id}.sbpx`,
        exists: true,
        size_bytes: 900,
        modified_at_unix: 1,
        recipient_id: id,
        recipient_label: `Person ${id}`,
    };
}

describe('C2: a person whose file the relay moved away from', () => {
    it('is not "Ready": the row says they need a new file, and a tap gives one', async () => {
        const onReplace = vi.fn();
        const onSend = vi.fn();
        const people = joinPeople([person(1, { file_behind: true }), person(2)], [file(1), file(2)]);
        expect(personStateOf(people[0])).toBe('behind');
        expect(personStateOf(people[1])).toBe('ready');
        const m = await rig.mount(
            <DensityProvider>
                <PeopleSection
                    t={en}
                    action={{ busy: null, outcome: null }}
                    loading={false}
                    people={people}
                    onAdd={noop}
                    onSend={onSend}
                    onRemake={noop}
                    onReplace={onReplace}
                    onRemoveAccess={noop}
                    onRemoveFromList={noop}
                />
            </DensityProvider>,
        );
        const row = byAttr(m.container, 'data-person', 'Person 1')!;
        expect(row.getAttribute('data-person-state')).toBe('behind');
        expect(visible(row)).toContain(en('pub.people.badge.needs_new_file'));
        expect(visible(row)).not.toContain(en('pub.people.badge.ready'));
        expect(byAttr(row, 'data-button', 'person-send')).toBeNull();
        await rig.click(byAttr(row, 'data-button', 'person-replace'));
        expect(onReplace).toHaveBeenCalledWith(expect.objectContaining({ id: 1 }));
        // The other person is untouched.
        const other = byAttr(m.container, 'data-person', 'Person 2')!;
        expect(other.getAttribute('data-person-state')).toBe('ready');
    });

    it('a missing file is still "No file", whatever the marker says', () => {
        const [p] = joinPeople([person(1, { file_behind: true })], [{ ...file(1), exists: false }]);
        expect(personStateOf(p)).toBe('no_file');
    });
});

// ---- C3 --------------------------------------------------------------------

function health(over: Partial<RelayHealth> = {}): RelayHealth {
    return {
        operator_id: 1,
        checked_at_unix: 1_765_000_000,
        from_cache: false,
        overall: 'working',
        server: 'running',
        management: 'answers',
        management_reason: '',
        keys_match: true,
        people_missing: 0,
        everyone_missing: false,
        ways: [
            { family: 'vless-reality', state: 'answers' },
            { family: 'naive', state: 'answers' },
        ],
        details: [],
        ...over,
    };
}

const NO_EVIDENCE: RotationRecommendation = {
    level: 'L1',
    confidence: 'low',
    reason: 'no evidence',
    reason_code: 'no_evidence_at_all',
    est_wallclock: '',
    override: [],
    grounded: false,
    evidence: { source: 'explanation', classifications: [], signals: [], unrecognised: [], absent: [] },
} as unknown as RotationRecommendation;

// The walk's health: the address in use does not answer, the relay
// answers on the server's own address.
const WALK = health({
    overall: 'not_working',
    address_problem: 'in_use_dead',
    dead_address: '49.12.115.59',
    ways: [{ family: 'vless-reality', state: 'no_answer' }],
});

describe('C3: Help me choose reads the health check', () => {
    it('the address in use does not answer: change the address', () => {
        const h = adviceFromHealth(WALK);
        expect(h).toEqual({ k: 'in_use_dead', ip: '49.12.115.59' });
        const v = adviceView(h, NO_EVIDENCE);
        expect(v.level).toBe('L3');
        expect(v.fromRecommender).toBe(false);
        expect(v.line).toEqual({ key: 'pub.health.addr.in_use_dead', ip: '49.12.115.59' });
    });

    it('another server on the address: change the address', () => {
        const h = adviceFromHealth(health({ overall: 'not_working', address_problem: 'in_use_wrong_server', dead_address: '203.0.113.9' }));
        expect(adviceView(h, null).level).toBe('L3');
    });

    it('the standby does not answer: its own step, no rung', () => {
        const v = adviceView(adviceFromHealth(health({ overall: 'partly', address_problem: 'standby_dead' })), NO_EVIDENCE);
        expect(v.level).toBeNull();
        expect(v.line?.key).toBe('pub.health.addr.standby_dead');
        expect(v.step).toBe('pub.danger.advice.health.standby_dead');
    });

    it('the address answers and a way does not: change the disguise', () => {
        const h = adviceFromHealth(
            health({ overall: 'partly', ways: [{ family: 'vless-reality', state: 'no_answer' }, { family: 'naive', state: 'answers' }] }),
        );
        expect(h).toEqual({ k: 'ways_failing' });
        expect(adviceView(h, NO_EVIDENCE).level).toBe('L2');
    });

    it('all fine and nothing recorded: say it answers; recorded failures still win', () => {
        const h = adviceFromHealth(health());
        expect(h).toEqual({ k: 'working' });
        expect(adviceView(h, NO_EVIDENCE).line?.key).toBe('pub.danger.advice.health.working');
        const grounded = { ...NO_EVIDENCE, level: 'L2', grounded: true, reason_code: 'sni_block' } as RotationRecommendation;
        expect(adviceView(h, grounded).fromRecommender).toBe(true);
    });

    it('no check, or nothing that picks a change: the recommender alone', () => {
        expect(adviceFromHealth(null)).toBeNull();
        expect(adviceFromHealth(health({ overall: 'unknown' }))).toBeNull();
        expect(adviceFromHealth(health({ checked_at_unix: 0 }))).toBeNull();
        expect(adviceFromHealth(health({ overall: 'not_working', server: 'stopped', management: 'no_answer', ways: [] }))).toBeNull();
        expect(adviceView(null, NO_EVIDENCE).fromRecommender).toBe(true);
    });

    it('on the card: the walk says "change the address" and names the dead address, not "no record"', async () => {
        handlers = {
            diagnostics_explain: () => {
                throw 'engine not up';
            },
            wizard_rotate_recommend: () => NO_EVIDENCE,
        };
        await rig.mount(<RotationAdvice t={en} operatorId={1} health={WALK} />);
        await rig.click(btn('rotation-advice'));
        await rig.settle(4);
        const card = tid('rotation-advice-card')!;
        expect(card.getAttribute('data-from')).toBe('health');
        const shown = visible(card);
        expect(shown).toContain(en('pub.danger.advice.suggests').replace('{rung}', en('pub.danger.advice.level.l3')));
        expect(shown).toContain(en('pub.health.addr.in_use_dead').replace('{ip}', '49.12.115.59'));
        expect(shown).not.toContain(en('pub.danger.advice.reason.no_evidence_at_all'));
    });

    it('a working relay with nothing recorded: one line', async () => {
        handlers = {
            diagnostics_explain: () => {
                throw 'engine not up';
            },
            wizard_rotate_recommend: () => NO_EVIDENCE,
        };
        await rig.mount(<RotationAdvice t={en} operatorId={1} health={health()} />);
        await rig.click(btn('rotation-advice'));
        await rig.settle(4);
        expect(visible(tid('rotation-advice-card')!)).toBe(en('pub.danger.advice.health.working'));
    });
});

// ---- C4 --------------------------------------------------------------------

const KEPT: KeptAddressSummary = {
    ip: '203.0.113.5',
    fip_id: '111',
    kept: 'standby_switch',
    at_unix: 1,
    safe_to_release: true,
    wait_on: 'none',
};

describe('C4: the old address a switch left, on the relay page', () => {
    it('is listed with its give-back, and the result is said under it', async () => {
        const released: unknown[] = [];
        handlers = {
            wizard_release_kept_address: (a) => {
                released.push(a);
                return { address: '203.0.113.5', code: 'released', still_billing: [] };
            },
        };
        const { ActionController: AC } = await import('./useAction');
        const ctl = new AC(() => ({ message: 'x', detail: '' }));
        let changed = 0;
        await rig.mount(
            <RelayKeptCard
                t={en}
                operatorId={4}
                kept={[KEPT]}
                canAct
                action={{ busy: null, run: ctl.run }}
                onChanged={() => changed++}
            />,
        );
        expect(visible(tid('relay-kept')!)).toContain(en('pub.relays.kept.old').replace('{ip}', '⁨203.0.113.5⁩'));
        await rig.click(btn('kept-give-back'));
        await rig.settle(3);
        expect(released).toEqual([{ operatorId: 4, address: '203.0.113.5', anyway: false }]);
        expect(changed).toBe(1);
        expect(visible(tid('release-results')!)).toContain(en('pub.relays.release.released'));
    });

    it('draws nothing with nothing kept', async () => {
        const m = await rig.mount(
            <RelayKeptCard t={en} operatorId={4} kept={[]} canAct action={{ busy: null, run: (async () => ({ ran: false, ok: false })) as never }} onChanged={noop} />,
        );
        expect(all(m.container, (x) => x.getAttribute?.('data-testid') === 'relay-kept')).toHaveLength(0);
    });
});

// ---- C5 --------------------------------------------------------------------

describe('C5: "Write this address down." with several addresses', () => {
    it('plural when the reserved addresses are listed beside the server', () => {
        expect(writeDownKey('198.51.100.1', [])).toBe('pub.relays.destroy.write_down');
        expect(writeDownKey('198.51.100.1', ['203.0.113.5', '203.0.113.6'])).toBe('pub.relays.destroy.write_down.many');
        expect(writeDownKey('198.51.100.1', ['198.51.100.1'])).toBe('pub.relays.destroy.write_down');
    });
});

// ---- strings ---------------------------------------------------------------

describe('wave 8 lane C strings', () => {
    const keys = [
        'pub.people.badge.needs_new_file',
        'pub.people.state.needs_new_file',
        'pub.danger.advice.health.working',
        'pub.danger.advice.health.ways_failing',
        'pub.danger.advice.health.standby_dead',
        'pub.relays.destroy.write_down.many',
    ];
    it('every new key is in English and Persian, and short', () => {
        for (const k of keys) {
            expect(EN[k], k).toBeTruthy();
            expect(FA[k], k).toBeTruthy();
            expect(FA[k], k).not.toMatch(/[A-Za-z]/);
            expect(EN[k].split(/\s+/).length, k).toBeLessThanOrEqual(12);
            expect(FA[k], k).not.toMatch(/بزنید/);
        }
    });
});
