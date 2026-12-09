// "This relay no longer exists" (CALM-TEXT): the next step and what may
// still cost money stay in view; the history, the auditor's English and
// the raw error text sit under one closed "Details".
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { AccountAuditReport } from './wizardCommands';

let audit: () => unknown = () => null;
vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string) => {
        if (cmd === 'wizard_account_audit') return audit();
        throw `E_NOT_BUILT: ${cmd} is not mocked`;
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
});

const { translate } = await import('../lib/i18n');
const { RelayGonePanel } = await import('./RelayGonePanel');
const en = (k: string) => translate('en', k);
const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const btn = (id: string) => byAttr(body(), 'data-button', id);
const text = () => body().textContent ?? '';

function report(over: Partial<AccountAuditReport> = {}): AccountAuditReport {
    return { provider: 'hetzner', resources: [], server_list_complete: true, warnings: [], ...over };
}

async function mount() {
    await rig.mount(<RelayGonePanel t={en} operatorId={1} />);
}
async function check() {
    await rig.click(btn('gone-check'));
    await rig.settle();
}
async function openDetails() {
    expect(btn('gone-details')?.getAttribute('aria-expanded')).toBe('false');
    await rig.click(btn('gone-details'));
    await rig.settle();
}

beforeEach(() => {
    audit = () => report();
});

describe('the relay-gone panel', () => {
    it('before the check: the next step and the money line in view, the history under a closed Details', async () => {
        await mount();
        expect(text()).toContain(en('pub.danger.gone.title'));
        expect(text()).toContain(en('pub.danger.gone.next'));
        expect(text()).toContain(en('pub.danger.gone.audit_why'));
        expect(btn('gone-check')?.textContent).toBe(en('pub.danger.gone.check'));
        expect(text()).not.toContain(en('pub.danger.gone.body'));
        await openDetails();
        expect(text()).toContain(en('pub.danger.gone.body'));
    });

    it('things found: one heading, a "Costs money" chip on the ones that bill, the auditor under Details', async () => {
        audit = () =>
            report({
                resources: [
                    { kind: 'server', id: '42', name: 'daal-1', verdict: 'orphan', reason: 'no relay record', hint: 'delete it', reclaimable: true, billing: true },
                    { kind: 'ssh_key', id: '7', name: 'daal-key', verdict: 'orphan', reason: 'unused key', hint: '', reclaimable: true, billing: false },
                ],
                warnings: ['volumes not listed'],
            });
        await mount();
        await check();
        expect(text()).not.toContain(en('pub.danger.gone.audit_why'));
        expect(text()).toContain(en('pub.danger.gone.found'));
        // The kind in plain words, the name as data; the id only under Details.
        expect(text()).toContain(`${en('pub.danger.gone.kind.server')} · daal-1`);
        expect(text()).toContain(`${en('pub.danger.gone.kind.key')} · daal-key`);
        expect(text()).not.toContain('ssh_key');
        expect(text()).not.toContain('server 42');
        const chips = byAttr(body(), 'data-testid', 'gone-billing');
        expect(chips?.textContent).toBe(en('pub.danger.gone.billing'));
        expect(text().split(en('pub.danger.gone.billing')).length - 1).toBe(1);
        expect(text()).not.toContain('no relay record');
        expect(text()).not.toContain('volumes not listed');
        await openDetails();
        expect(text()).toContain('server 42 · no relay record');
        expect(text()).toContain('ssh_key 7');
        expect(text()).toContain('volumes not listed');
    });

    it('a list that could not be read whole, things found: one red line in view, the cause under Details', async () => {
        audit = () =>
            report({
                server_list_complete: false,
                resources: [{ kind: 'floating-ip', id: '9', name: 'daal-v4', verdict: 'orphan', reason: '', hint: '', reclaimable: true, billing: true }],
            });
        await mount();
        await check();
        expect(text()).toContain(en('pub.danger.gone.incomplete'));
        expect(text()).toContain(`${en('pub.danger.gone.kind.address')} · daal-v4`);
        expect(text()).not.toContain(en('pub.danger.gone.incomplete_why'));
        await openDetails();
        expect(text()).toContain(en('pub.danger.gone.incomplete_why'));
        expect(text()).toContain('floating-ip 9');
    });

    it('nothing found on a list that could not be read whole: the money line in view, no line about a list (RR-03)', async () => {
        audit = () => report({ server_list_complete: false });
        await mount();
        await check();
        // Floor 7: something may still cost money; there is no list for
        // "This list may be incomplete." to be about.
        expect(tid('gone-report')?.textContent).toBe(en('pub.danger.gone.audit_why'));
        expect(tid('gone-money')?.textContent).toBe(en('pub.danger.gone.audit_why'));
        expect(text()).not.toContain(en('pub.danger.gone.incomplete'));
        expect(text()).not.toContain(en('pub.danger.gone.nothing'));
        expect(text()).not.toContain(en('pub.danger.gone.nothing_unproven'));
        expect(text()).not.toContain(en('pub.danger.gone.incomplete_why'));
        await openDetails();
        expect(text()).toContain(en('pub.danger.gone.nothing_unproven'));
        expect(text()).toContain(en('pub.danger.gone.incomplete_why'));
    });

    it('nothing found but the check warned: never "nothing is left", the money line stays in view (R1)', async () => {
        audit = () => report({ warnings: ['could not list floating IPs: a reserved address bills'] });
        await mount();
        await check();
        expect(text()).not.toContain(en('pub.danger.gone.nothing'));
        expect(tid('gone-report')?.textContent).toBe(en('pub.danger.gone.audit_why'));
        expect(text()).not.toContain('could not list floating IPs');
        await openDetails();
        expect(text()).toContain('could not list floating IPs');
    });

    it('nothing found: one line', async () => {
        await mount();
        await check();
        expect(tid('gone-report')?.textContent).toBe(en('pub.danger.gone.nothing'));
    });

    it('the check failed: one plain line in view, the raw text under Details', async () => {
        audit = () => {
            throw 'dial tcp: i/o timeout';
        };
        await mount();
        await check();
        // What was not reached is the hosting company, not a relay: the
        // general line (CALM-TEXT danger-address design 2 §2.5).
        expect(tid('gone-error')?.textContent).toBe(en('pub.fail.generic'));
        expect(text()).not.toContain(en('pub.fail.unreachable'));
        expect(text()).not.toContain('i/o timeout');
        await openDetails();
        const raw = byAttr(body(), 'data-raw', 'true');
        expect(raw?.textContent).toBe('dial tcp: i/o timeout');
        expect(raw?.getAttribute('dir')).toBe('ltr');
    });
});
