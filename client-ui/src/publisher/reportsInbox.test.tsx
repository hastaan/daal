// The reports inbox (specs/field-test-v1.md §7, §10.3), through the real
// command wrappers (wizardCommands.ts) against a fake shell table:
// connect (and its refusals), get new reports, one row per report with
// "Sender not verified" on every row, the full viewer on a tap, Delete,
// Paste a report; the Accounts row; the person's "Test phone" switch.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { ArtifactInfo, InboxItem, RecipientSummary, Tester } from './wizardCommands';
import FULL from '../../../bundle/go/fieldtestreport/testdata/full.json?raw';

type Handler = (a: Record<string, unknown> | undefined) => unknown;
let table: Record<string, Handler> = {};
const calls: { cmd: string; args: unknown }[] = [];
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => {
        calls.push({ cmd, args });
        const h = table[cmd];
        return h ? Promise.resolve().then(() => h(args)) : Promise.reject(`not mocked: ${cmd}`);
    },
}));
vi.mock('@tauri-apps/plugin-dialog', () => ({ open: async () => null }));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

const FULL_ID = JSON.parse(FULL).report_id as string;
const SLOT_REF = JSON.parse(FULL).tester.slot_ref as string;

const { translate } = await import('../lib/i18n');
const { ReportsInbox, inboxApi } = await import('./ReportsInbox');
const { PeopleSection, joinPeople } = await import('./PeopleSection');
const t = (k: string) => translate('en', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const tid = (root: FakeNode, id: string) => byAttr(root, 'data-testid', id);
const status = (connected: boolean, reports = 0) => ({ connected, script_made: true, reports, waiting: 0, lost: 0, last_fetch_unix: 0 });
const item = (id: string, tester: string, over: Partial<InboxItem> = {}): InboxItem => ({
    id,
    kind: 'daal-fieldtest-v1',
    tester,
    slot_ref: SLOT_REF,
    trigger: 'person',
    made_at: '2026-12-13T10:14:05.123Z',
    received_at_unix: 1_800_000_000,
    source: 'inbox',
    short: false,
    ...over,
});

const copied: string[] = [];
const saved: [string, string][] = [];
const api = { ...inboxApi, copy: async (s: string) => void copied.push(s), saveJson: async (n: string, j: string) => void saved.push([n, j]) };

beforeEach(() => {
    calls.length = 0;
    copied.length = 0;
    saved.length = 0;
    table = {};
});

describe('not connected', () => {
    it('copy the script, paste the address, connect; each refusal is its own line', async () => {
        let connected = false;
        table.wizard_report_inbox_status = () => status(connected);
        table.wizard_report_inbox_script = () => ({ script: 'var DROP_KEY_B64 = "k";', manifest: '{"webapp":{}}' });
        table.wizard_report_inbox_list = () => [];
        const refusals: [string, string][] = [
            ['E_INBOX_IS_UPDATE_CHANNEL: x', 'pub.ft.inbox.err.update_channel'],
            ['E_INBOX_NOT_DROP: x', 'pub.ft.inbox.err.not_drop'],
            ['E_INBOX_UNREACHABLE: x', 'pub.ft.inbox.err.unreachable'],
            ['E_INBOX_DRIVE: x', 'pub.ft.inbox.err.drive'],
        ];
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        expect(tid(m.container, 'reports-inbox')?.getAttribute('data-connected')).toBe('false');
        expect(m.container.textContent).toContain(t('pub.ft.inbox.account_note'));
        await rig.click(btn(m.container, 'inbox-copy-script'));
        expect(copied).toEqual(['var DROP_KEY_B64 = "k";']);
        // appsscript.json is the second file pasted (Repair 1, UI-2).
        await rig.click(btn(m.container, 'inbox-copy-manifest'));
        expect(copied).toEqual(['var DROP_KEY_B64 = "k";', '{"webapp":{}}']);
        expect(calls.some((c) => c.cmd === 'wizard_report_inbox_script')).toBe(true);
        const field = all(m.container, (n) => n.nodeName === 'INPUT')[0];
        expect(field?.getAttribute('placeholder')).toBe(t('pub.ft.inbox.paste_hint'));
        await rig.type(field, ' https://script.google.com/macros/s/AKfycbx/exec ');
        for (const [err, key] of refusals) {
            table.wizard_report_inbox_connect = () => Promise.reject(err);
            await rig.click(btn(m.container, 'inbox-connect'));
            expect(tid(m.container, 'inbox-failure')?.textContent).toBe(t(key));
            expect(tid(m.container, 'reports-inbox')?.getAttribute('data-connected')).toBe('false');
        }
        table.wizard_report_inbox_connect = () => {
            connected = true;
            return status(true);
        };
        await rig.click(btn(m.container, 'inbox-connect'));
        expect(calls.filter((c) => c.cmd === 'wizard_report_inbox_connect').pop()?.args).toEqual({
            url: 'https://script.google.com/macros/s/AKfycbx/exec',
        });
        expect(tid(m.container, 'reports-inbox')?.getAttribute('data-connected')).toBe('true');
        expect(m.container.textContent).toContain(t('pub.ft.inbox.connected'));
    });
});

describe('connected', () => {
    function shell(items: InboxItem[], got = 2) {
        let list = items;
        let fetched = false;
        table.wizard_report_inbox_status = () => status(true, list.length);
        table.wizard_report_inbox_list = () => (fetched || got === 0 ? list : []);
        table.wizard_report_inbox_fetch = () => {
            fetched = true;
            return { new_reports: got, waiting: 0, lost: 0, more: false };
        };
        table.wizard_report_inbox_get = (a) => (a?.id === FULL_ID ? FULL : Promise.reject('E_INBOX_NO_REPORT: gone'));
        table.wizard_report_inbox_delete = (a) => {
            list = list.filter((i) => i.id !== a?.id);
        };
    }

    it('says which kind stopped working for everyone, and nothing while it works for one of them', async () => {
        const at = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
        const passes = (last: string) =>
            JSON.stringify({
                passes: (
                    [
                        [300, 'carried'],
                        [20, 'not_carrying'],
                        [10, last],
                    ] as const
                ).map(([min, result], n) => ({ n, start: at(min), verdict: 'all_failed', tries: [{ route: 'rA', family: 'vless-reality', result, off_ms: 0 }] })),
            });
        let last = 'not_carrying';
        const two = [item('a1', 'Sara', { slot_ref: 's1', made_at: at(5) }), item('b1', 'Ali', { slot_ref: 's2', made_at: at(4) })];
        shell(two, 0);
        table.wizard_report_inbox_list = () => [...two];
        table.wizard_report_inbox_get = (a) => passes(a?.id === 'a1' ? 'not_carrying' : last);
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.settle();
        expect(tid(m.container, 'inbox-dead-ways')?.textContent).toBe(t('pub.ft.inbox.dead_ways').replace('{ways}', 'VLESS Reality'));
        last = 'carried';
        await rig.click(btn(m.container, 'inbox-fetch'));
        await rig.settle();
        expect(tid(m.container, 'inbox-dead-ways')).toBeNull();
    });

    it('gets new reports: one row each, the name or the slot, unverified on every row', async () => {
        shell([item(FULL_ID, 'Sara'), item('00000000000000ff', '', { trigger: 'pass_failed' })]);
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        expect(tid(m.container, 'inbox-list')).toBeNull();
        await rig.click(btn(m.container, 'inbox-fetch'));
        expect(tid(m.container, 'inbox-result')?.textContent).toBe(t('pub.ft.inbox.got').replace('{n}', '2'));
        const rows = all(m.container, (n) => n.getAttribute?.('data-report') != null);
        // The row's time is the report's own day, year and all (formatDate
        // takes seconds: milliseconds made it a year in the far future).
        expect(rows[0].textContent).toContain('2026');
        expect(rows[0].textContent).toContain('Dec');
        expect(rows).toHaveLength(2);
        expect(rows[0].textContent).toContain('Sara');
        expect(rows[1].textContent).toContain(SLOT_REF);
        expect(rows[1].textContent).toContain('pass_failed');
        for (const r of rows) expect(r.textContent).toContain(t('pub.ft.inbox.unverified'));
    });

    it('asks on while there is more, and a failure keeps the reports that came', async () => {
        shell([item(FULL_ID, 'Sara')]);
        let rounds = 0;
        const first = table.wizard_report_inbox_fetch;
        table.wizard_report_inbox_fetch = (a) => {
            rounds += 1;
            if (rounds === 9) return Promise.reject('E_INBOX_UNREACHABLE: unreachable');
            return { ...(first(a) as object), more: true };
        };
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, 'inbox-fetch'));
        expect(rounds).toBe(9);
        expect(tid(m.container, 'inbox-failure')).not.toBeNull();
        expect(all(m.container, (n) => n.getAttribute?.('data-report') != null)).toHaveLength(1);
    });

    // FT walk finding d: «1 new reports».
    it('one new report is singular, in English and Persian', async () => {
        shell([item(FULL_ID, 'Sara')], 1);
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, 'inbox-fetch'));
        expect(tid(m.container, 'inbox-result')?.textContent).toBe('1 new report');
        expect(translate('fa', 'pub.ft.inbox.got.one')).toBe('۱ گزارش تازه');
        expect(translate('fa', 'pub.ft.inbox.got')).toBe('{n} گزارش تازه');
    });

    it('nothing new says so', async () => {
        shell([], 0);
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, 'inbox-fetch'));
        expect(tid(m.container, 'inbox-result')?.textContent).toBe(t('pub.ft.inbox.none'));
    });

    it('a tap opens the full viewer: every section, copy as text, save as JSON, delete', async () => {
        shell([item(FULL_ID, 'Sara')], 0);
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, `inbox-row-${FULL_ID}`));
        expect(calls.find((c) => c.cmd === 'wizard_report_inbox_get')?.args).toEqual({ id: FULL_ID });
        const view = tid(m.container, 'ft-report');
        expect(view).toBeTruthy();
        expect(tid(m.container, 'ft-tester')?.textContent).toBe('Sara');
        expect(tid(m.container, 'ft-head')?.textContent).toContain(t('pub.ft.inbox.unverified'));
        for (const s of ['tries', 'networks', 'life', 'ladder', 'nettest', 'uploads', 'log']) {
            expect(byAttr(m.container, 'data-section', s), s).toBeTruthy();
        }
        await rig.click(btn(m.container, 'ft-section-tries'));
        expect(byAttr(m.container, 'data-after-net-test', '1')).toBeTruthy();
        await rig.click(btn(m.container, 'ft-copy'));
        expect(copied[0]).toContain('tester: Sara');
        expect(copied[0]).toContain(t('pub.ft.inbox.unverified'));
        await rig.click(btn(m.container, 'ft-save-json'));
        expect(saved).toEqual([[`daal-report-${FULL_ID}.json`, FULL]]);
        await rig.click(btn(m.container, 'inbox-delete'));
        expect(calls.find((c) => c.cmd === 'wizard_report_inbox_delete')?.args).toEqual({ id: FULL_ID });
        expect(tid(m.container, 'ft-report')).toBeNull();
        expect(all(m.container, (n) => n.getAttribute?.('data-report') != null)).toHaveLength(0);
    });

    it('a pasted report opens with the same viewer; a bad paste is one line', async () => {
        shell([], 0);
        table.wizard_report_open_text = (a) =>
            String(a?.text).startsWith('-----') ? FULL : Promise.reject('E_REPORT_NOT_A_REPORT: not armored');
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, 'inbox-paste'));
        const area = all(m.container, (n) => n.nodeName === 'TEXTAREA')[0];
        await rig.type(area, 'hello');
        await rig.click(btn(m.container, 'inbox-paste-open'));
        expect(tid(m.container, 'inbox-failure')?.textContent).toBe(t('netTest.open.notReport'));
        await rig.type(area, '-----BEGIN DAAL REPORT-----');
        await rig.click(btn(m.container, 'inbox-paste-open'));
        expect(calls.filter((c) => c.cmd === 'wizard_report_open_text').pop()?.args).toEqual({ text: '-----BEGIN DAAL REPORT-----' });
        expect(tid(m.container, 'ft-report')).toBeTruthy();
    });

    it('a pasted report is named from the list read after the paste', async () => {
        let list: InboxItem[] = [];
        table.wizard_report_inbox_status = () => status(true, list.length);
        table.wizard_report_inbox_list = () => list;
        table.wizard_report_open_text = () => {
            list = [item(FULL_ID, 'Sara', { source: 'pasted' })];
            return FULL;
        };
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={api} />);
        await rig.click(btn(m.container, 'inbox-paste'));
        await rig.type(all(m.container, (n) => n.nodeName === 'TEXTAREA')[0], '-----BEGIN DAAL REPORT-----');
        await rig.click(btn(m.container, 'inbox-paste-open'));
        expect(tid(m.container, 'ft-tester')?.textContent).toBe('Sara');
    });

    it('where a download goes nowhere (no saveJson) the JSON button copies it', async () => {
        shell([item(FULL_ID, 'Sara')], 0);
        const noSave = { ...api, saveJson: undefined };
        const m = await rig.mount(<ReportsInbox t={t} onClose={() => {}} api={noSave} />);
        await rig.click(btn(m.container, `inbox-row-${FULL_ID}`));
        const b = btn(m.container, 'ft-save-json');
        expect(b?.textContent).toContain(t('pub.ft.view.copy_json'));
        await rig.click(b);
        expect(copied).toEqual([FULL]);
        expect(saved).toEqual([]);
    });
});

describe('the Accounts row', () => {
    it('shows the inbox, connected or not, and opens it', async () => {
        table.wizard_report_inbox_status = () => status(true);
        table.wizard_report_inbox_list = () => [];
        const { default: AccountsPage } = await import('./AccountsPage');
        const m = await rig.mount(<AccountsPage t={t} onBack={() => {}} backLabel="Relays" />);
        expect(byAttr(m.container, 'data-account', 'inbox')?.getAttribute('data-connected')).toBe('true');
        expect(tid(m.container, 'account-inbox-state')?.textContent).toBe(t('pub.ft.inbox.connected'));
        await rig.click(btn(m.container, 'account-inbox'));
        expect(tid(m.container, 'reports-inbox')).toBeTruthy();
    });

    it('an older shell: not connected, nothing breaks', async () => {
        const { default: AccountsPage } = await import('./AccountsPage');
        const m = await rig.mount(<AccountsPage t={t} onBack={() => {}} backLabel="Relays" />);
        expect(byAttr(m.container, 'data-account', 'inbox')?.getAttribute('data-connected')).toBe('false');
    });
});

describe("a person's Test phone switch", () => {
    const FP = 'ab'.repeat(32);
    const person = (over: Partial<RecipientSummary> = {}): RecipientSummary =>
        ({
            id: 3,
            operator_id: 7,
            name: 'r3',
            display_name: 'Sara',
            address_str: 'daal1qq',
            fingerprint_hex: FP,
            provisioned_at_unix: 1_763_500_000,
            revoked_at_unix: 0,
            sbpx_path: '/stage/3.sbpx',
            ...over,
        }) as RecipientSummary;
    const file: ArtifactInfo = {
        kind: 'sbpx',
        path: '/stage/3.sbpx',
        exists: true,
        size_bytes: 900,
        modified_at_unix: 1_763_500_000,
        recipient_id: 3,
        recipient_label: 'Sara',
    } as ArtifactInfo;
    const mount = (r = person(), busy: string | null = null) =>
        rig.mount(
            <PeopleSection
                t={t}
                action={{ busy, outcome: null }}
                loading={false}
                people={joinPeople([r], [file])}
                onAdd={() => {}}
                onSend={() => {}}
                onRemake={() => {}}
                onReplace={() => {}}
                onRemoveAccess={() => {}}
                onRemoveFromList={() => {}}
            />,
        );
    const shell = (o: { inbox: boolean; testRelay?: boolean; testers?: Tester[] }) => {
        table.wizard_report_inbox_status = () => status(o.inbox);
        table.wizard_test_relay_status = () => ({
            operator_id: 7,
            is_test_relay: o.testRelay === true,
            has_key: false,
            people_on_relay: 1,
            everyone_file: false,
        });
        table.wizard_fieldtest_testers = () => o.testers ?? [];
    };

    it('without an inbox: nothing', async () => {
        shell({ inbox: false });
        const m = await mount();
        expect(tid(m.container, 'tester-switch')).toBeNull();
    });

    it('on the Test relay: nothing', async () => {
        shell({ inbox: true, testRelay: true });
        const m = await mount();
        expect(tid(m.container, 'tester-switch')).toBeNull();
    });

    it('an older shell (no relay id on the row): nothing', async () => {
        shell({ inbox: true });
        const m = await mount(person({ operator_id: undefined }));
        expect(tid(m.container, 'tester-switch')).toBeNull();
    });

    it('turning it on: the until line, and the file needs a new one; off: back to ready', async () => {
        shell({ inbox: true });
        table.wizard_fieldtest_tester_set = (a) => ({
            operator_id: 7,
            recipient: FP,
            on: a?.on === true,
            until: a?.on === true ? '2027-02-11' : '',
            needs_new_file: a?.on === true,
            revoke_sent: a?.on !== true,
            refresh_note_published: false,
        });
        const m = await mount();
        const sw = tid(m.container, 'tester-switch');
        expect(sw?.getAttribute('data-on')).toBe('0');
        expect(sw?.textContent).toContain(t('pub.ft.tester.toggle'));
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('ready');
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(calls.find((c) => c.cmd === 'wizard_fieldtest_tester_set')?.args).toEqual({ operatorId: 7, recipient: FP, on: true });
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
        expect(tid(m.container, 'tester-until')?.textContent).toContain(t('pub.ft.tester.until').split('{date}')[0]);
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('behind');
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(calls.filter((c) => c.cmd === 'wizard_fieldtest_tester_set').pop()?.args).toEqual({ operatorId: 7, recipient: FP, on: false });
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('0');
        expect(tid(m.container, 'tester-until')).toBeNull();
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('ready');
    });

    it('off while the file here still carries the slot: "Needs a new file", ready once a new one is made', async () => {
        // Finding j (FT walk 2026-12-13): the pre-off file stayed "ready",
        // was sent again, and kept test mode on until the inbox revoked it.
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false }],
        });
        table.wizard_fieldtest_tester_set = () => ({
            operator_id: 7,
            recipient: FP,
            on: false,
            until: '',
            needs_new_file: true,
            revoke_sent: true,
            refresh_note_published: true,
        });
        const React = await import('react');
        let setFile: (f: ArtifactInfo) => void = () => {};
        function Harness() {
            const [f, set] = React.useState(file);
            setFile = set;
            return (
                <PeopleSection
                    t={t}
                    action={{ busy: null, outcome: null }}
                    loading={false}
                    people={joinPeople([person()], [f])}
                    onAdd={() => {}}
                    onSend={() => {}}
                    onRemake={() => {}}
                    onReplace={() => {}}
                    onRemoveAccess={() => {}}
                    onRemoveFromList={() => {}}
                />
            );
        }
        const m = await rig.mount(<Harness />);
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('ready');
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('0');
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('behind');
        await React.act(async () => setFile({ ...file, modified_at_unix: file.modified_at_unix + 300, size_bytes: 880 }));
        await rig.settle();
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('ready');
    });

    it('turned on, then a new file made: the row is ready again, not "Needs a new file"', async () => {
        // FT walk 2026-12-13: the badge outlived the new file until a reload.
        shell({ inbox: true });
        table.wizard_fieldtest_tester_set = () => ({
            operator_id: 7,
            recipient: FP,
            on: true,
            until: '2027-02-11',
            needs_new_file: true,
            revoke_sent: false,
            refresh_note_published: false,
        });
        const React = await import('react');
        let setFile: (f: ArtifactInfo) => void = () => {};
        function Harness() {
            const [f, set] = React.useState(file);
            setFile = set;
            return (
                <PeopleSection
                    t={t}
                    action={{ busy: null, outcome: null }}
                    loading={false}
                    people={joinPeople([person()], [f])}
                    onAdd={() => {}}
                    onSend={() => {}}
                    onRemake={() => {}}
                    onReplace={() => {}}
                    onRemoveAccess={() => {}}
                    onRemoveFromList={() => {}}
                />
            );
        }
        const m = await rig.mount(<Harness />);
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('behind');
        await React.act(async () => setFile({ ...file, modified_at_unix: file.modified_at_unix + 2580, size_bytes: 1010 }));
        await rig.settle();
        expect(byAttr(m.container, 'data-person', 'Sara')?.getAttribute('data-person-state')).toBe('ready');
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
    });

    it('the until line names the real day and year', async () => {
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false }],
        });
        const m = await mount();
        expect(tid(m.container, 'tester-until')?.textContent).toContain('2027');
        expect(tid(m.container, 'tester-until')?.textContent).toContain('Feb');
    });

    it('a test that ended by its date says so, with the day', async () => {
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2026-11-01', on: false, ended: true }],
        });
        const m = await mount();
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('0');
        const line = tid(m.container, 'tester-ended')?.textContent ?? '';
        expect(line).toContain(t('pub.ft.tester.ended').split('{date}')[0]);
        expect(line).toContain('2026');
        expect(line).toContain('Nov');
    });

    it('off while the revoke did not go: not fully off, and Try again turns it off again', async () => {
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false }],
        });
        let sent = false;
        table.wizard_fieldtest_tester_set = () => ({
            operator_id: 7,
            recipient: FP,
            on: false,
            until: '',
            needs_new_file: false,
            revoke_sent: sent,
            refresh_note_published: false,
            refresh_note_problem: '',
        });
        const m = await mount();
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('pending');
        expect(tid(m.container, 'tester-off-pending')?.textContent).toBe(t('pub.ft.tester.off_unfinished'));
        sent = true;
        await rig.click(btn(m.container, 'tester-off-retry'));
        expect(calls.filter((c) => c.cmd === 'wizard_fieldtest_tester_set').pop()?.args).toEqual({ operatorId: 7, recipient: FP, on: false });
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('0');
        expect(tid(m.container, 'tester-off-pending')).toBeNull();
        expect(btn(m.container, 'tester-off-retry')).toBeNull();
    });

    it('an off that did not finish still says so after a reload, with Try again', async () => {
        shell({
            inbox: true,
            testers: [
                {
                    operator_id: 7,
                    recipient: FP,
                    name: 'Sara',
                    slot_ref: 'a1b2c3d4',
                    until: '2027-02-11',
                    on: false,
                    ended: false,
                    off_pending: true,
                },
            ],
        });
        const m = await mount();
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('pending');
        expect(tid(m.container, 'tester-off-pending')?.textContent).toBe(t('pub.ft.tester.off_unfinished'));
        expect(btn(m.container, 'tester-off-retry')).not.toBeNull();
    });

    it('off while the refresh note did not reach its places: not fully off', async () => {
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false }],
        });
        table.wizard_fieldtest_tester_set = () => ({
            operator_id: 7,
            recipient: FP,
            on: false,
            until: '',
            needs_new_file: false,
            revoke_sent: true,
            refresh_note_published: false,
            refresh_note_problem: 'mirrors_short',
        });
        const m = await mount();
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('pending');
    });

    it('while a change is under way it shows where it goes and says so; a second tap sends nothing (walk 2026-12-14)', async () => {
        shell({ inbox: true });
        let answer: (v: unknown) => void = () => {};
        table.wizard_fieldtest_tester_set = (a) =>
            new Promise((res) => {
                answer = () =>
                    res({
                        operator_id: 7,
                        recipient: FP,
                        on: a?.on === true,
                        until: '2027-02-11',
                        needs_new_file: true,
                        revoke_sent: false,
                        refresh_note_published: false,
                    });
            });
        // Another action of the page is running (the new file's send):
        // the switch is not greyed out by it.
        const m = await mount(person(), 'send:/stage/3.sbpx');
        const toggle = () => btn(m.container, 'tester-toggle');
        expect(toggle()?.getAttribute('disabled')).toBeNull();
        await rig.click(toggle());
        const sw = tid(m.container, 'tester-switch');
        expect(sw?.getAttribute('data-busy')).toBe('1');
        expect(toggle()?.getAttribute('aria-checked')).toBe('true');
        expect(toggle()?.getAttribute('disabled')).toBeNull();
        expect(tid(m.container, 'tester-saving')?.textContent).toBe(t('pub.fb.saving'));
        await rig.click(toggle());
        expect(calls.filter((c) => c.cmd === 'wizard_fieldtest_tester_set')).toHaveLength(1);
        answer(null);
        await rig.settle(4);
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-busy')).toBeNull();
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
        expect(tid(m.container, 'tester-saving')).toBeNull();
    });

    it('while this person\'s file is being made the switch waits and says so; it sends nothing (review of 9be3e78c)', async () => {
        shell({ inbox: true });
        table.wizard_fieldtest_tester_set = () => {
            throw new Error('the switch must not reach the shell while the file is made');
        };
        const m = await mount(person(), 'remake:3');
        const sw = () => tid(m.container, 'tester-switch');
        expect(sw()?.getAttribute('data-busy')).toBe('1');
        expect(sw()?.getAttribute('aria-busy')).toBe('true');
        expect(tid(m.container, 'tester-making')?.textContent).toBe(t('pub.recipients.rotating'));
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(calls.filter((c) => c.cmd === 'wizard_fieldtest_tester_set')).toHaveLength(0);
        expect(btn(m.container, 'tester-toggle')?.getAttribute('aria-checked')).toBe('false');
        // Someone else's file: the switch is free.
        const other = await mount(person(), 'remake:4');
        expect(tid(other.container, 'tester-making')).toBeNull();
        expect(tid(other.container, 'tester-switch')?.getAttribute('data-busy')).toBeNull();
    });

    it('while the switch is saving, nothing makes this person a file (review of 9be3e78c)', async () => {
        shell({ inbox: true });
        let answer: (v: unknown) => void = () => {};
        table.wizard_fieldtest_tester_set = () =>
            new Promise((res) => {
                answer = () =>
                    res({
                        operator_id: 7,
                        recipient: FP,
                        on: true,
                        until: '2027-02-11',
                        needs_new_file: true,
                        revoke_sent: false,
                        refresh_note_published: false,
                    });
            });
        const remade: number[] = [];
        const m = await rig.mount(
            <PeopleSection
                t={t}
                action={{ busy: null, outcome: null }}
                loading={false}
                people={joinPeople([person({ sbpx_path: '' })], [])}
                onAdd={() => {}}
                onSend={() => {}}
                onRemake={(r) => remade.push(r.id)}
                onReplace={(r) => remade.push(r.id)}
                onRemoveAccess={() => {}}
                onRemoveFromList={() => {}}
            />,
        );
        expect(btn(m.container, 'person-remake')?.getAttribute('disabled')).toBeNull();
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-busy')).toBe('1');
        expect(btn(m.container, 'person-remake')?.getAttribute('disabled')).not.toBeNull();
        await rig.click(btn(m.container, 'person-remake'));
        expect(remade).toEqual([]);
        answer(null);
        await rig.settle(4);
        expect(btn(m.container, 'person-remake')?.getAttribute('disabled')).toBeNull();
    });

    it('each refusal of the switch says what it is', async () => {
        shell({ inbox: true });
        const m = await mount();
        for (const [err, text] of [
            ['E_TESTER_LIMIT: a relay has at most 16 test phones', t('pub.ft.tester.err.limit')],
            ['E_INBOX_NOT_CONNECTED: connect the reports inbox first', t('pub.ft.tester.err.no_inbox')],
            ['E_CUSTODY_LOCKED: x', t('pub.fail.locked')],
        ] as const) {
            table.wizard_fieldtest_tester_set = () => Promise.reject(err);
            await rig.click(btn(m.container, 'tester-toggle'));
            expect(m.container.textContent, err).toContain(text);
        }
    });

    it('a tester already on shows on with its date; a refusal changes nothing', async () => {
        shell({
            inbox: true,
            testers: [{ operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false }],
        });
        table.wizard_fieldtest_tester_set = () => Promise.reject('E_INBOX_UNREACHABLE: no');
        const m = await mount();
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
        await rig.click(btn(m.container, 'tester-toggle'));
        expect(tid(m.container, 'tester-switch')?.getAttribute('data-on')).toBe('1');
        expect(m.container.textContent).toContain(t('pub.ft.inbox.err.unreachable'));
    });

    // FT walk 2026-12-14, finding a: a relay with no update place leaves a
    // held test phone without a recovery window. One line under the test
    // phone, with a button that turns one on; nothing while one is on.
    it('a test phone on a relay with no update place: one line and Turn on', async () => {
        const on: Tester = { operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false };
        shell({ inbox: true, testers: [on] });
        let asked = 0;
        const place = (missing: boolean) =>
            rig.mount(
                <PeopleSection
                    t={t}
                    action={{ busy: null, outcome: null }}
                    loading={false}
                    people={joinPeople([person(), person({ id: 4, name: 'r4', display_name: 'Ali', fingerprint_hex: 'cd'.repeat(32) })], [file])}
                    onAdd={() => {}}
                    onSend={() => {}}
                    onRemake={() => {}}
                    onReplace={() => {}}
                    onRemoveAccess={() => {}}
                    onRemoveFromList={() => {}}
                    updatePlace={{ missing, onTurnOn: () => void asked++ }}
                />,
            );
        const m = await place(true);
        expect(all(m.container, (n) => n.getAttribute('data-testid') === 'tester-needs-place')).toHaveLength(1);
        expect(tid(m.container, 'tester-needs-place')?.textContent).toContain(t('pub.ft.tester.needs_place'));
        await rig.click(btn(m.container, 'tester-place-on'));
        expect(asked).toBe(1);
        await rig.unmountAll();
        expect(tid((await place(false)).container, 'tester-needs-place')).toBeNull();
        // Nobody is a test phone: nothing.
        await rig.unmountAll();
        shell({ inbox: true, testers: [] });
        expect(tid((await place(true)).container, 'tester-needs-place')).toBeNull();
    });

    // Finding c: for a person just switched to a test phone, «Give a new
    // file» says it is the new file that turns test mode on.
    it('a test phone whose file lacks the slot: the new-file step says it is for test mode', async () => {
        const on: Tester = { operator_id: 7, recipient: FP, name: 'Sara', slot_ref: 'a1b2c3d4', until: '2027-02-11', on: true, ended: false };
        shell({ inbox: true, testers: [on] });
        const why: (string | undefined)[] = [];
        const view = (r: RecipientSummary) =>
            rig.mount(
                <PeopleSection
                    t={t}
                    action={{ busy: null, outcome: null }}
                    loading={false}
                    people={joinPeople([r], [file])}
                    onAdd={() => {}}
                    onSend={() => {}}
                    onRemake={() => {}}
                    onReplace={(_r, w) => void why.push(w)}
                    onRemoveAccess={() => {}}
                    onRemoveFromList={() => {}}
                />,
            );
        const m = await view(person({ file_behind: true, file_needs_test: true }));
        await rig.click(btn(m.container, 'person-replace'));
        expect(why).toEqual(['test']);
        await rig.unmountAll();
        // Behind for another reason (an update place went on): the plain step.
        const m2 = await view(person({ file_behind: true, file_needs_test: false }));
        await rig.click(btn(m2.container, 'person-replace'));
        expect(why).toEqual(['test', undefined]);
        expect(t('pub.recipients.rotate.body_test')).not.toBe('pub.recipients.rotate.body_test');
    });
});
