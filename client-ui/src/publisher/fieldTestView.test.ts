// The field-test viewer's data (specs/field-test-v1.md §10.3), against
// the L1 golden vectors (bundle/go/fieldtestreport/testdata) and the L3
// network test sample (test-rigs/field-probe/sample-report-v2-test.json):
// every section is there, every field reaches a row, and the dot-free
// rule holds on the screen and in the copied text.
import { describe, expect, it } from 'vitest';
import FULL from '../../../bundle/go/fieldtestreport/testdata/full.json?raw';
import SHORT from '../../../bundle/go/fieldtestreport/testdata/short.json?raw';
import SAMPLE_V2 from '../../../test-rigs/field-probe/sample-report-v2-test.json?raw';
import enJson from '../i18n/d2/d2-extra.en.json';
import faJson from '../i18n/d2/d2-extra.fa.json';
import {
    SECTIONS,
    WITHHELD,
    fieldTestText,
    inboxFailureKey,
    isNamedPath,
    parseFieldTest,
    shownStrings,
    shownValue,
} from './fieldTestView';
import { parseReport, reportText } from './reportView';

const en = enJson as Record<string, string>;
const fa = faJson as Record<string, string>;
const t = (k: string) => en[k] ?? k;

/** Every leaf of a JSON value as [path, value]. */
function leaves(v: unknown, path = ''): [string, unknown][] {
    if (v && typeof v === 'object' && !Array.isArray(v)) {
        return Object.entries(v as Record<string, unknown>).flatMap(([k, x]) => leaves(x, path ? `${path}.${k}` : k));
    }
    if (Array.isArray(v)) return v.flatMap((x, i) => leaves(x, `${path}[${i}]`));
    return [[path, v]];
}

/** The rule, checked on any text: a dotted value from the report shows
 *  only when its path is named (times keep their fraction). */
function checkRule(raw: string, shown: string, prefix = '') {
    const TIME = /^\d{4}-\d{2}-\d{2}T[\d:.]+Z$/;
    const all = leaves(JSON.parse(raw), prefix);
    const named = all.filter(([p, v]) => typeof v === 'string' && isNamedPath(p)).map(([, v]) => v as string);
    for (const [path, v] of all) {
        if (typeof v !== 'string' || !v.includes('.') || TIME.test(v)) continue;
        if (isNamedPath(path)) expect(shown, `named ${path}`).toContain(v);
        // (A withheld value that is also part of a named one, such as
        // diagnostics' engine version inside app.engine, shows there.)
        else if (!named.some((n) => n.includes(v))) expect(shown, `withheld ${path}=${v}`).not.toContain(v);
    }
}

describe('a full bundle (L1 golden full.json)', () => {
    const v = parseFieldTest(FULL)!;
    const b = JSON.parse(FULL);

    it('is read as a field-test bundle with its header', () => {
        expect(v.kind).toBe('bundle');
        expect(v.reportId).toBe(b.report_id);
        expect(v.trigger).toBe(b.trigger);
        expect(v.madeAt).toBe(b.made_at);
        expect(v.until).toBe(b.until);
        expect(v.slotRef).toBe(b.tester.slot_ref);
        expect(v.app).toContain(b.app.version);
        expect(v.app).toContain(b.app.engine);
        expect(v.device).toContain(b.device.model);
    });

    it('has every section, each with something in it', () => {
        expect(v.sections.map((s) => s.id)).toEqual(SECTIONS);
        for (const s of v.sections) expect(s.blocks.length, s.id).toBeGreaterThan(0);
        for (const s of v.sections) expect(en[s.titleKey] && fa[s.titleKey], s.titleKey).toBeTruthy();
    });

    it('the tries timeline: each pass, each try with its fields, after_net_test marked', () => {
        const tries = v.sections.find((s) => s.id === 'tries')!;
        const pass = b.passes[0];
        const head = tries.blocks[0];
        expect(head.head).toContain(`#${pass.n}`);
        expect(head.head).toContain(pass.start);
        expect(head.head).toContain(pass.verdict);
        expect(head.afterNetTest).toBe(pass.after_net_test === true);
        const text = fieldTestText(t, v, '');
        for (const tr of pass.tries) {
            for (const k of ['route', 'family', 'result']) if (tr[k] && !String(tr[k]).includes('.')) expect(text).toContain(String(tr[k]));
            for (const k of ['phase', 'stop', 'took_ms', 'dial_ms', 'connect_ms']) {
                expect(text, k).toContain(`${k}: ${tr[k]}`);
            }
        }
    });

    it('every field of the bundle reaches a row (named by its key)', () => {
        const text = fieldTestText(t, v, '');
        for (const [path, val] of leaves(b)) {
            if (val === '' || val === null) continue;
            const key = path.replace(/\[\d+\]/g, '').split('.').pop()!;
            // A plain word is there as it is; anything else under its key
            // (array elements of plain values join into their field's row).
            if (typeof val === 'string' && !val.includes('.')) expect(text, path).toContain(val);
            else expect(text, path).toContain(key);
            if (typeof val === 'number' && path !== 'v') expect(text, path).toContain(String(val));
        }
    });

    it('keeps the dot-free rule on the screen and in the copied text', () => {
        const all = shownStrings(v).join('\n');
        checkRule(FULL, all);
        checkRule(FULL, fieldTestText(t, v, 'Sara'));
        // The named fields are really shown (the rule is not "hide all").
        expect(all).toContain(b.networks[0].dns_servers[0]);
    });

    it('a dotted value anywhere else is withheld', () => {
        const odd = JSON.parse(FULL);
        odd.passes[0].tries[0].msg = 'dial tcp 203.0.113.9:443: reset';
        odd.log[0].m = 'relay at relay.example.com';
        odd.life[1].kind = 'x.y';
        odd.networks[0].colo = 'a.b';
        odd.probe.network_label = 'evil.example';
        const w = parseFieldTest(JSON.stringify(odd))!;
        const s = fieldTestText(t, w, '');
        expect(s).not.toContain('203.0.113.9');
        expect(s).not.toContain('relay.example.com');
        expect(s).not.toContain('evil.example');
        expect(s).toContain(WITHHELD);
        checkRule(JSON.stringify(odd), s);
    });

    it('says the sender is not verified, with the tester\'s name when known', () => {
        const s = fieldTestText(t, v, 'Sara');
        expect(s).toContain(en['pub.ft.inbox.unverified']);
        expect(s).toContain('tester: Sara');
        expect(fieldTestText(t, v, '')).toContain(`tester: ${b.tester.slot_ref}`);
    });

    it('the network test inside it is whole: role, finding variants, signals, failures', () => {
        const nt = v.sections.find((s) => s.id === 'nettest')!;
        const text = nt.blocks.flatMap((x) => [x.head, ...x.rows.map((r) => `${r.k}: ${r.v}`)]).join('\n');
        for (const p of b.probe.probes) {
            expect(text).toContain(p.target_role);
            for (const k of Object.keys(p.signals ?? {})) expect(text).toContain(`signals.${k}`);
        }
        for (const f of b.probe.failures ?? []) expect(text).toContain(f.category);
    });
});

// Field finding 2026-12-15: another app's Always-on VPN closed Android's
// permission screen unseen, and the report said nothing. The VPN
// permission step's vpn entries show under App and phone, step in the
// heading, with elapsed_ms and other_vpn; the net record's other_vpn too.
describe('the VPN permission step (field finding 2026-12-15)', () => {
    const b = JSON.parse(FULL);
    b.life.push(
        { at: '2026-12-15T09:00:00.000Z', kind: 'vpn', what: 'consent_asked', gen: 0, origin: 'user', why: 'prepare', retry: 0, other_vpn: true },
        {
            at: '2026-12-15T09:00:00.180Z',
            kind: 'vpn',
            what: 'consent_blocked',
            gen: 0,
            origin: 'user',
            why: 'fast_return',
            retry: 0,
            elapsed_ms: 180,
            other_vpn: true,
        },
    );
    b.networks[0].other_vpn = true;
    const raw = JSON.stringify(b);
    const v = parseFieldTest(raw)!;

    it('shows each step under App and phone, its word in the heading', () => {
        const life = v.sections.find((x) => x.id === 'life')!;
        expect(en[life.titleKey]).toBe('App and phone');
        const blocked = life.blocks.find((x) => x.head.endsWith('vpn consent_blocked'))!;
        expect(blocked).toBeTruthy();
        expect(blocked.rows).toEqual(
            expect.arrayContaining([
                { k: 'what', v: 'consent_blocked' },
                { k: 'why', v: 'fast_return' },
                { k: 'elapsed_ms', v: '180' },
                { k: 'other_vpn', v: 'yes' },
            ]),
        );
        expect(life.blocks.some((x) => x.head.endsWith('vpn consent_asked'))).toBe(true);
        // A vpn entry from the service keeps its step in the heading too.
        expect(life.blocks.some((x) => / vpn start$/.test(x.head))).toBe(true);
    });

    it('the net record says another VPN was up, and the text keeps the rule', () => {
        const nets = v.sections.find((x) => x.id === 'networks')!;
        expect(nets.blocks[0].rows).toEqual(expect.arrayContaining([{ k: 'other_vpn', v: 'yes' }]));
        const text = fieldTestText(t, v, '');
        expect(text).toContain('other_vpn: yes');
        expect(text).toContain('elapsed_ms: 180');
        checkRule(raw, text);
    });
});

describe('a short bundle (L1 golden short.json)', () => {
    it('is read, short, with what it carries', () => {
        const v = parseFieldTest(SHORT)!;
        expect(v.kind).toBe('bundle');
        expect(v.short).toBe(true);
        checkRule(SHORT, shownStrings(v).join('\n'));
        checkRule(SHORT, fieldTestText(t, v, ''));
    });
});

describe('the network test sample with its test block (L3)', () => {
    const r = JSON.parse(SAMPLE_V2);

    it('the v2 viewer keeps the target role, finding variants, every signal and failures', () => {
        const v = parseReport(SAMPLE_V2)!;
        const roles = new Set(v.probes.map((p) => p.role));
        for (const p of r.probes) expect(roles.has(p.target_role)).toBe(true);
        // Two A1 rows differ by variant and role: not two identical lines.
        const text = reportText(t, v);
        const a1 = text.split('\n').filter((l) => l.startsWith('- A1 '));
        expect(new Set(a1).size).toBe(a1.length);
        for (const p of r.probes) for (const k of Object.keys(p.signals)) expect(text).toContain(`${k}=`);
        for (const f of r.failures) expect(text).toContain(`${f.category}=${f.count_bucket}`);
        expect(v.failures).toHaveLength(r.failures.length);
        expect(v.test.length).toBeGreaterThan(0);
    });

    it('a finding with a variant is its own line', () => {
        const odd = { ...r, findings: [...r.findings, { question: 'resolver_recurses_foreign_zone', variant: 'a', answer: 'yes', basis: ['A5'] }, { question: 'resolver_recurses_foreign_zone', variant: 'aaaa', answer: 'no', basis: ['A5'] }] };
        const v = parseReport(JSON.stringify(odd))!;
        const lines = reportText(t, v).split('\n').filter((l) => l.includes('resolver_recurses_foreign_zone'));
        expect(lines).toHaveLength(2);
        expect(lines[0]).not.toBe(lines[1]);
    });

    it('the test block shows its named fields and nothing else dotted', () => {
        const v = parseFieldTest(SAMPLE_V2)!;
        expect(v.kind).toBe('report');
        const all = shownStrings(v).join('\n');
        expect(all).toContain(r.test.resolvers[0]);
        expect(all).toContain(r.test.trace.ip);
        checkRule(SAMPLE_V2, all, 'probe');
        const v2 = parseReport(SAMPLE_V2)!;
        const text = reportText(t, v2);
        for (const ip of r.test.resolvers) expect(text).toContain(ip);
        // The copied v2 text has no dotted value outside the named fields.
        for (const [path, val] of leaves(r)) {
            if (typeof val !== 'string' || !val.includes('.') || /^\d{4}-/.test(val)) continue;
            if (!isNamedPath(`probe.${path}`)) expect(text, path).not.toContain(val);
        }
    });
});

describe('the rule itself', () => {
    it('names exactly the fields of §3.5 rule 3, app.version and app.engine', () => {
        expect(shownValue('networks[2].dns_servers[0]', '10.0.0.1')).toBe('10.0.0.1');
        expect(shownValue('networks[0].public_ip', '198.51.100.7')).toBe('198.51.100.7');
        expect(shownValue('probe.test.trace.ip', '198.51.100.7')).toBe('198.51.100.7');
        expect(shownValue('probe.test.probes[3].answers[1]', '203.0.113.1')).toBe('203.0.113.1');
        expect(shownValue('app.version', '0.3.0')).toBe('0.3.0');
        expect(shownValue('app.engine', 'daal-core-0.9.0')).toBe('daal-core-0.9.0');
        expect(shownValue('networks[0].colo', 'x.y')).toBe(WITHHELD);
        expect(shownValue('diagnostics.engine_version', '0.9.0')).toBe(WITHHELD);
        expect(shownValue('log[0].m', 'a.b')).toBe(WITHHELD);
        expect(shownValue('made_at', '2026-12-13T10:14:05.123Z')).toBe('2026-12-13T10:14:05.123Z');
        expect(shownValue('x', true)).toBe('yes');
        expect(shownValue('x', 3.5)).toBe('3.5');
        expect(shownValue('x', 'a‮b')).toBe('a b');
    });

    it('anything that is not a bundle or a v2 report is refused', () => {
        expect(parseFieldTest('nope')).toBeNull();
        expect(parseFieldTest('{"kind":"other"}')).toBeNull();
        expect(parseFieldTest('[]')).toBeNull();
    });

    it('an inbox failure is one plain line per code', () => {
        expect(inboxFailureKey('E_INBOX_IS_UPDATE_CHANNEL: x')).toBe('pub.ft.inbox.err.update_channel');
        expect(inboxFailureKey('E_INBOX_NOT_DROP: x')).toBe('pub.ft.inbox.err.not_drop');
        expect(inboxFailureKey('E_INBOX_UNREACHABLE: x')).toBe('pub.ft.inbox.err.unreachable');
        expect(inboxFailureKey('E_INBOX_DRIVE: x')).toBe('pub.ft.inbox.err.drive');
        expect(inboxFailureKey('E_TEST_RELAY_HAS_TESTERS: x')).toBe('pub.ft.err.has_testers');
        expect(inboxFailureKey('E_TESTER_LIMIT: x')).toBe('pub.ft.tester.err.limit');
        expect(inboxFailureKey('E_INBOX_NOT_CONNECTED: x')).toBe('pub.ft.tester.err.no_inbox');
        // The update channel's own refusal is the add-on card's (addonErrors.ts).
        expect(inboxFailureKey('E_GOOGLE_IS_INBOX: x')).toBe('pub.fail.generic');
        expect(inboxFailureKey(new Error('boom'))).toBe('pub.fail.generic');
    });

    it('every new string is in English and Persian', () => {
        const keys = Object.keys(en).filter((k) => k.startsWith('pub.ft.'));
        expect(keys.length).toBe(37);
        for (const k of keys) expect(fa[k], k).toBeTruthy();
    });
});
