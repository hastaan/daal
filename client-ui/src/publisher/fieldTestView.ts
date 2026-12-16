// fieldTestView — a field-test report (`daal-fieldtest-v1`,
// specs/field-test-v1.md §3), turned into sections of plain rows for the
// publisher's full viewer, and into text to copy.
//
// The report is UNTRUSTED: anyone holding a tester's slot and token can
// make one. The opener (`daal-deploy report-open`) has validated it
// against the schema; this file shows EVERY field, as data, and keeps
// one rule of its own:
//
//   DOT-FREE RULE (§10.3). A value with a `.` is shown only in the named
//   fields of §3.5 rule 3 (the tester's own network: DNS servers, public
//   IP, private DNS name, the network test's resolvers, trace IP, DNS
//   answers and resolver) and `app.version` / `app.engine`. Anywhere
//   else a dotted value is replaced by `=withheld`, so nothing shaped
//   like a relay address or name reaches the screen or "Copy as text".
//   A time (`2026-12-13T10:14:05.123Z`) is a closed shape, not a name:
//   its fraction dot is kept. Numbers and booleans have no dot to hide.
//
// The same rows feed the screen and the copied text.

export const WITHHELD = '=withheld';

/** Paths (array indexes written `[]`) whose values may carry a dot. */
const NAMED = new Set([
    'networks[].dns_servers[]',
    'networks[].public_ip',
    'networks[].private_dns_name',
    'probe.test.resolvers[]',
    'probe.test.trace.ip',
    'probe.test.probes[].answers[]',
    'probe.test.probes[].resolver',
    // The network test's own build and target list version (v2 report
    // `app`): closed shapes of the schema, a version's dots (Repair 1, UI-4).
    'probe.app.build',
    'probe.app.targets_list_version',
    'app.version',
    'app.engine',
]);

/** A bundle time: closed shape, its dot is the fraction. */
const TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d{1,9})?)?Z$/;

/** Longest value shown in one row (log lines are 300 at most). */
const MAX_VALUE = 400;

export function isNamedPath(path: string): boolean {
    return NAMED.has(path.replace(/\[\d+\]/g, '[]'));
}

/** One value as shown, under the dot-free rule. */
export function shownValue(path: string, v: unknown): string {
    if (v === null || v === undefined) return '-';
    if (typeof v === 'boolean') return v ? 'yes' : 'no';
    if (typeof v === 'number') return Number.isFinite(v) ? String(v) : '-';
    if (typeof v !== 'string') return WITHHELD;
    if (v === '') return '';
    if (v.includes('.') && !TIME.test(v) && !isNamedPath(path)) return WITHHELD;
    // Control characters (bidi overrides included) never reach the page.
    const clean = v.replace(/[\u0000-\u001f\u007f‎‏‪-‮⁦-⁩]/g, ' ');
    return clean.length > MAX_VALUE ? `${clean.slice(0, MAX_VALUE)}…` : clean;
}

export interface Row {
    /** The field's name relative to its block (data, not a sentence). */
    k: string;
    v: string;
}

export interface Block {
    /** A short heading of codes and times, already under the rule. */
    head: string;
    rows: Row[];
    /** A pass made < 6 h after a network test on this phone. */
    afterNetTest?: boolean;
    /** A log line at error level. */
    error?: boolean;
}

export type SectionId = 'tries' | 'networks' | 'life' | 'ladder' | 'nettest' | 'uploads' | 'log';
export const SECTIONS: SectionId[] = ['tries', 'networks', 'life', 'ladder', 'nettest', 'uploads', 'log'];

export interface Section {
    id: SectionId;
    titleKey: string;
    blocks: Block[];
}

export interface FieldTestView {
    /** `bundle`, or `report` for a network test report on its own. */
    kind: 'bundle' | 'report';
    /** `daal-fieldtest-v1 v1`, or `v2` for a network test report. */
    schema: string;
    reportId: string;
    trigger: string;
    madeAt: string;
    until: string;
    short: boolean;
    slotRef: string;
    seq: string;
    /** App and phone, one line each. */
    app: string;
    device: string;
    sections: Section[];
}

function obj(v: unknown): Record<string, unknown> | null {
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
}
function arr(v: unknown): unknown[] {
    return Array.isArray(v) ? v : [];
}

/** Every leaf of `v` as a row: `k` relative to `base`, the rule applied
 *  with the full path. Arrays of plain values join into one row. */
export function flatten(v: unknown, path: string, rel = ''): Row[] {
    const o = obj(v);
    if (o) {
        const out: Row[] = [];
        for (const [k, x] of Object.entries(o)) {
            out.push(...flatten(x, path ? `${path}.${k}` : k, rel ? `${rel}.${k}` : k));
        }
        return out;
    }
    if (Array.isArray(v)) {
        if (v.every((x) => x === null || typeof x !== 'object')) {
            return [{ k: rel, v: v.map((x, i) => shownValue(`${path}[${i}]`, x)).join(', ') }];
        }
        const out: Row[] = [];
        v.forEach((x, i) => out.push(...flatten(x, `${path}[${i}]`, `${rel}[${i}]`)));
        return out;
    }
    return [{ k: rel, v: shownValue(path, v) }];
}

/** The rows of `o` except `skip`. */
function rowsOf(o: Record<string, unknown>, path: string, skip: string[] = []): Row[] {
    const out: Row[] = [];
    for (const [k, x] of Object.entries(o)) {
        if (skip.includes(k)) continue;
        out.push(...flatten(x, `${path}.${k}`, k));
    }
    return out;
}

function s(o: Record<string, unknown> | null, k: string, path: string): string {
    return o ? shownValue(`${path}.${k}`, o[k]) : '';
}

/** The network test (a v2 report, with its test block when present) as
 *  blocks: summary, each probe with its role and every signal, findings
 *  with their variants, failures, then the test block (§3.9). Nothing of
 *  the report is left out (the v2 viewer losses, fixed). */
export function netTestBlocks(probe: unknown, path = 'probe'): Block[] {
    const p = obj(probe);
    if (!p) return [];
    const out: Block[] = [];
    out.push({
        head: `${s(p, 'report_id', path)} ${s(p, 'generated_hour_bucket', path)}`.trim(),
        rows: rowsOf(p, path, ['probes', 'findings', 'failures', 'test', 'notes']),
    });
    arr(p.probes).forEach((x, i) => {
        const q = obj(x);
        if (!q) return;
        const pp = `${path}.probes[${i}]`;
        out.push({
            head: [s(q, 'id', pp), s(q, 'name', pp), s(q, 'target_role', pp), s(q, 'variant', pp)]
                .filter((v) => v !== '')
                .join(' '),
            rows: rowsOf(q, pp, ['id', 'name']),
        });
    });
    const findings = arr(p.findings);
    if (findings.length > 0) {
        out.push({
            head: 'findings',
            rows: findings.map((x, i) => {
                const f = obj(x) ?? {};
                const fp = `${path}.findings[${i}]`;
                const q = shownValue(`${fp}.question`, f.question);
                const variant = f.variant ? ` (${shownValue(`${fp}.variant`, f.variant)})` : '';
                const basis = arr(f.basis).map((b, j) => shownValue(`${fp}.basis[${j}]`, b)).join(',');
                return { k: `${q}${variant}`, v: `${shownValue(`${fp}.answer`, f.answer)} [${basis}]` };
            }),
        });
    }
    const failures = arr(p.failures);
    if (failures.length > 0) {
        out.push({
            head: 'failures',
            rows: failures.map((x, i) => {
                const f = obj(x) ?? {};
                const fp = `${path}.failures[${i}]`;
                return { k: shownValue(`${fp}.category`, f.category), v: `count_bucket ${shownValue(`${fp}.count_bucket`, f.count_bucket)}` };
            }),
        });
    }
    if (typeof p.notes === 'string' && p.notes.trim() !== '') {
        out.push({ head: 'notes', rows: [{ k: 'notes', v: shownValue(`${path}.notes`, p.notes) }] });
    }
    out.push(...testBlocks(p.test, `${path}.test`));
    return out;
}

/** The network test's `test` block (§3.9) as blocks: its summary, each
 *  probe's timings and raw answers, the download curve, the step log. */
export function testBlocks(test: unknown, tp = 'probe.test'): Block[] {
    const out: Block[] = [];
    const t = obj(test);
    if (t) {
        out.push({ head: 'test', rows: rowsOf(t, tp, ['probes', 'curve', 'log']) });
        arr(t.probes).forEach((x, i) => {
            const q = obj(x);
            if (!q) return;
            const pp = `${tp}.probes[${i}]`;
            out.push({
                head: `test ${[s(q, 'id', pp), s(q, 'variant', pp)].filter((v) => v !== '').join(' ')}`,
                rows: rowsOf(q, pp, ['id', 'variant']),
            });
        });
        const curve = arr(t.curve);
        if (curve.length > 0) {
            out.push({
                head: 'test curve',
                rows: [
                    {
                        k: 't_ms:bytes',
                        v: curve
                            .map((x, i) => {
                                const c = obj(x) ?? {};
                                return `${shownValue(`${tp}.curve[${i}].t_ms`, c.t_ms)}:${shownValue(`${tp}.curve[${i}].bytes`, c.bytes)}`;
                            })
                            .join(' '),
                    },
                ],
            });
        }
        const log = arr(t.log);
        if (log.length > 0) {
            out.push({ head: 'test log', rows: log.map((l, i) => ({ k: String(i + 1), v: shownValue(`${tp}.log[${i}]`, l) })) });
        }
    }
    return out;
}

function passBlocks(b: Record<string, unknown>): Block[] {
    const out: Block[] = [];
    arr(b.passes).forEach((x, i) => {
        const p = obj(x);
        if (!p) return;
        const pp = `passes[${i}]`;
        out.push({
            head: `#${s(p, 'n', pp)} ${s(p, 'start', pp)} ${s(p, 'dur_ms', pp)} ms ${s(p, 'verdict', pp)}`,
            rows: rowsOf(p, pp, ['n', 'start', 'tries']),
            afterNetTest: p.after_net_test === true,
        });
        arr(p.tries).forEach((y, j) => {
            const t = obj(y);
            if (!t) return;
            const tp = `${pp}.tries[${j}]`;
            out.push({
                head: `  ${s(t, 'route', tp)} · relay ${s(t, 'relay', tp)} · ${s(t, 'family', tp)} ${s(t, 'variant', tp)} · ${s(t, 'result', tp)}`,
                rows: rowsOf(t, tp, ['route']),
            });
        });
    });
    return out;
}

function listBlocks(b: Record<string, unknown>, key: string, head: (o: Record<string, unknown>, p: string) => string): Block[] {
    const out: Block[] = [];
    arr(b[key]).forEach((x, i) => {
        const o = obj(x);
        if (!o) return;
        const p = `${key}[${i}]`;
        out.push({ head: head(o, p), rows: rowsOf(o, p, ['at']) });
    });
    return out;
}

/** A life entry's heading: when and what kind, and for a `vpn` entry
 *  its step, so the VPN permission step (consent_blocked: another app's
 *  Always-on VPN, field finding 2026-12-15) reads at a glance. */
function lifeHead(o: Record<string, unknown>, p: string): string {
    const head = `${s(o, 'at', p)} ${s(o, 'kind', p)}`;
    return o.kind === 'vpn' && typeof o.what === 'string' ? `${head} ${s(o, 'what', p)}` : head;
}

/** Read a field-test bundle (or a v2 network test report on its own),
 *  or null for anything else. */
export function parseFieldTest(raw: string): FieldTestView | null {
    let v: unknown;
    try {
        v = JSON.parse(raw);
    } catch {
        return null;
    }
    const b = obj(v);
    if (!b) return null;
    if (b.schema_version === 2) {
        return {
            kind: 'report',
            schema: 'v2',
            reportId: shownValue('probe.report_id', b.report_id),
            trigger: 'network_test',
            madeAt: shownValue('probe.generated_hour_bucket', b.generated_hour_bucket),
            until: '',
            short: false,
            slotRef: '',
            seq: '',
            app: '',
            device: shownValue('probe.platform', b.platform),
            sections: [{ id: 'nettest', titleKey: 'pub.ft.view.nettest', blocks: netTestBlocks(b) }],
        };
    }
    if (b.kind !== 'daal-fieldtest-v1') return null;
    const app = obj(b.app);
    const dev = obj(b.device);
    const tester = obj(b.tester);
    const lifeExtra: Block[] = [];
    for (const k of ['app', 'device', 'dropped', 'cut']) {
        const o = obj(b[k]);
        if (o) lifeExtra.push({ head: k, rows: rowsOf(o, k) });
    }
    if (obj(b.diagnostics)) lifeExtra.push({ head: 'diagnostics', rows: rowsOf(obj(b.diagnostics)!, 'diagnostics') });
    const sections: Section[] = [
        { id: 'tries', titleKey: 'pub.ft.view.tries', blocks: passBlocks(b) },
        {
            id: 'networks',
            titleKey: 'pub.ft.view.networks',
            blocks: [
                ...listBlocks(b, 'networks', (o, p) => `${s(o, 'at', p)} ${s(o, 'src', p)} ${s(o, 'kind', p)} ${s(o, 'net_ref', p)}`),
                ...listBlocks(b, 'netmem', (o, p) => `memory ${s(o, 'net_ref', p)} ${s(o, 'route', p)}`),
            ],
        },
        {
            id: 'life',
            titleKey: 'pub.ft.view.life',
            blocks: [...listBlocks(b, 'life', lifeHead), ...lifeExtra],
        },
        {
            id: 'ladder',
            titleKey: 'pub.ft.view.ladder',
            blocks: listBlocks(b, 'ladder', (o, p) => `${s(o, 'at', p)} ${s(o, 'trigger', p)} ${s(o, 'pack_ref', p)}`),
        },
        { id: 'nettest', titleKey: 'pub.ft.view.nettest', blocks: netTestBlocks(b.probe) },
        {
            id: 'uploads',
            titleKey: 'pub.ft.view.uploads',
            blocks: listBlocks(b, 'uploads', (o, p) => `${s(o, 'at', p)} ${s(o, 'path', p)} ${s(o, 'answer', p)}`),
        },
        {
            id: 'log',
            titleKey: 'pub.ft.view.log',
            blocks: arr(b.log).length
                ? [
                      {
                          head: '',
                          rows: arr(b.log).map((x, i) => {
                              const l = obj(x) ?? {};
                              const lp = `log[${i}]`;
                              return { k: `${shownValue(`${lp}.t`, l.t)}${l.e === true ? ' E' : ''}`, v: shownValue(`${lp}.m`, l.m) };
                          }),
                      },
                  ]
                : [],
        },
    ];
    return {
        kind: 'bundle',
        schema: `daal-fieldtest-v1 v${shownValue('v', b.v)}`,
        reportId: shownValue('report_id', b.report_id),
        trigger: shownValue('trigger', b.trigger),
        madeAt: shownValue('made_at', b.made_at),
        until: shownValue('until', b.until),
        short: b.short === true,
        slotRef: tester ? shownValue('tester.slot_ref', tester.slot_ref) : '',
        seq: shownValue('seq', b.seq),
        app: app ? [s(app, 'version', 'app'), s(app, 'commit', 'app'), s(app, 'engine', 'app')].filter((x) => x).join(' · ') : '',
        device: dev
            ? [s(dev, 'maker', 'device'), s(dev, 'model', 'device'), `${s(dev, 'platform', 'device')} ${s(dev, 'release', 'device')}`.trim(), dev.sdk ? `sdk ${s(dev, 'sdk', 'device')}` : '']
                  .filter((x) => x)
                  .join(' · ')
            : '',
        sections,
    };
}

/** The report as plain text, rows and all, under the same rule. */
export function fieldTestText(t: (k: string) => string, v: FieldTestView, tester: string): string {
    const lines: string[] = [];
    lines.push(`${t('pub.ft.inbox.title')} ${v.reportId}`);
    lines.push(`${t('pub.ft.inbox.unverified')}`);
    lines.push(`schema: ${v.schema}`);
    if (tester || v.slotRef) lines.push(`tester: ${tester || v.slotRef}${v.slotRef ? ` (slot_ref: ${v.slotRef})` : ''}`);
    if (v.seq) lines.push(`report_id: ${v.reportId} seq: ${v.seq}${v.short ? ' short' : ''}`);
    lines.push(`trigger: ${v.trigger}`);
    if (v.madeAt) lines.push(`made_at: ${v.madeAt}`);
    if (v.until) lines.push(`until: ${v.until}`);
    if (v.app) lines.push(`app: ${v.app}`);
    if (v.device) lines.push(`device: ${v.device}`);
    for (const sec of v.sections) {
        if (sec.blocks.length === 0) continue;
        lines.push('');
        lines.push(`== ${t(sec.titleKey)}`);
        for (const b of sec.blocks) {
            if (b.head) lines.push(`${b.head}${b.afterNetTest ? ' [after_net_test]' : ''}`);
            for (const r of b.rows) lines.push(`  ${r.k}: ${r.v}`);
        }
    }
    return lines.join('\n');
}

/** Every string value shown anywhere in a view (tests: the rule). */
export function shownStrings(v: FieldTestView): string[] {
    const out = [v.reportId, v.trigger, v.madeAt, v.until, v.slotRef, v.app, v.device];
    for (const sec of v.sections) {
        for (const b of sec.blocks) {
            out.push(b.head);
            for (const r of b.rows) out.push(r.k, r.v);
        }
    }
    return out;
}

/** What a failed inbox step means, as a key. */
export function inboxFailureKey(e: unknown): string {
    const msg = typeof e === 'string' ? e : e instanceof Error ? e.message : String(e ?? '');
    // (E_GOOGLE_IS_INBOX is the update channel's own refusal, shown by
    // the add-on card: addonErrors.ts.)
    if (msg.startsWith('E_INBOX_IS_UPDATE_CHANNEL')) return 'pub.ft.inbox.err.update_channel';
    if (msg.startsWith('E_TESTER_LIMIT')) return 'pub.ft.tester.err.limit';
    if (msg.startsWith('E_INBOX_NOT_CONNECTED')) return 'pub.ft.tester.err.no_inbox';
    if (msg.startsWith('E_INBOX_NOT_DROP') || msg.startsWith('E_INBOX_BAD_ADDRESS')) return 'pub.ft.inbox.err.not_drop';
    if (msg.startsWith('E_INBOX_UNREACHABLE')) return 'pub.ft.inbox.err.unreachable';
    if (msg.startsWith('E_INBOX_DRIVE')) return 'pub.ft.inbox.err.drive';
    if (msg.startsWith('E_TEST_RELAY_HAS_TESTERS')) return 'pub.ft.err.has_testers';
    if (msg.startsWith('E_DEPLOY_TOO_OLD')) return 'pub.fail.deploy_too_old';
    if (msg.startsWith('E_CUSTODY_LOCKED') || msg.startsWith('E_CUSTODY_WRONG_PASS')) return 'pub.fail.locked';
    if (msg.startsWith('E_REPORT_NOT_A_REPORT')) return 'netTest.open.notReport';
    if (msg.startsWith('E_REPORT_NOT_OURS')) return 'netTest.open.notOurs';
    if (msg.startsWith('E_REPORT_NO_KEY')) return 'netTest.open.noKey';
    return 'pub.fail.generic';
}
