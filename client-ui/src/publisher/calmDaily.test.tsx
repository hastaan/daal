// CALM-TEXT, group "publisher-daily": the lines on the safety floor are
// in view with nothing opened, and what moved into a fold sits in one
// closed «Details» per card or sheet, and opens.
//
// Two kinds of fold: the Disclosure primitive (a button with
// aria-expanded, children mounted only while open: "opens" is a click)
// and WhatIsThis (a <details>, the text in the page but closed; the mini
// DOM does not toggle it, so "opens" is: the text is inside it).
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

const answer: { fn: (cmd: string, args?: Record<string, unknown>) => Promise<unknown> } = {
    fn: () => new Promise(() => {}),
};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => answer.fn(cmd, args),
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const { translate } = await import('../lib/i18n');
const { HealthPanel } = await import('./HealthPanel');
const { healthFixture, nowUnix } = await import('./relayHealth');
const { EveryoneFileSheet } = await import('./EveryoneFileSection');
const { RenewBanner, RenewSheet } = await import('./RenewSheet');
const { RelayDestroySheet } = await import('./RelayListPage');
const { FailureSplit } = await import('./FailureSplit');
const { useAction } = await import('./useAction');
const { SendSheet } = await import('./ui');
const en = (k: string) => translate('en', k);

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
});

const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (id: string) => byAttr(body(), 'data-button', id);

/** Text outside every <details>: what the person sees with nothing opened. */
function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}

/** A Disclosure fold: labelled Details, closed by default. */
function closedDisclosure(id: string): FakeNode {
    const b = btn(id);
    expect(b, id).not.toBeNull();
    expect(b!.nodeName).toBe('BUTTON');
    expect(b!.getAttribute('aria-expanded')).toBe('false');
    expect(b!.textContent).toBe(en('ui.details'));
    return b!;
}

/** A WhatIsThis fold: a closed <details> labelled Details. */
function closedDetails(id: string): FakeNode {
    const summary = btn(id);
    expect(summary, id).not.toBeNull();
    expect(summary!.nodeName).toBe('SUMMARY');
    expect(summary!.textContent).toBe(en('ui.details'));
    const details = summary!.parentNode!;
    expect(details.nodeName).toBe('DETAILS');
    expect(details.getAttribute('open')).toBeNull();
    return details;
}

describe('health card', () => {
    const failing = healthFixture({
        overall: 'partly',
        keys_match: false,
        people_missing: 2,
        ways: [{ family: 'hysteria2', state: 'no_answer' }],
        details: ['mgmt 203.0.113.24:8443 answered in 212 ms'],
    });

    it('the hedge and the failing lines are in view; why and the checklist are in one closed Details that opens', async () => {
        await rig.mount(
            <HealthPanel t={en} health={failing} busy={false} failed={null} now={nowUnix()} onCheck={() => {}} />,
        );
        const shown = visible(body());
        // The hedge (MUST KEEP 7), short.
        // ("this phone" on a phone, "this computer" on a computer.)
        expect(shown.includes(en('pub.health.hedge')) || shown.includes(en('pub.health.hedge_desktop'))).toBe(true);
        // Serious and floor-4 lines stay on the card.
        expect(shown).toContain(en('pub.health.keys_changed'));
        // No banner above this card: it says the banner's own sentence.
        expect(shown).toContain(en('pub.renew.banner.missing').replace('{n}', '2'));
        expect(shown).toContain(`${en('pub.health.family.hysteria2')}: no answer`);
        // One fold, closed: the limit and the raw text are not mounted.
        const b = closedDisclosure('health-details');
        expect(btn('health-why')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.health.limits'));
        expect(body().textContent).not.toContain('answered in 212 ms');
        await rig.click(b);
        expect(b.getAttribute('aria-expanded')).toBe('true');
        expect(body().textContent).toContain(en('pub.health.limits'));
        expect(body().textContent).toContain('answered in 212 ms');
        // L9: the changed key's one Details line.
        expect(body().textContent).toContain(en('pub.relay_keys_changed.more'));
    });

    it('with the people count in the banner above, the card keeps the shared-file line (floor 4)', async () => {
        await rig.mount(
            <HealthPanel
                t={en}
                health={healthFixture({ overall: 'partly', people_missing: 2, everyone_missing: true })}
                busy={false}
                failed={null}
                now={nowUnix()}
                onCheck={() => {}}
                bannerKey="pub.renew.banner.missing"
            />,
        );
        const shown = visible(body());
        expect(shown).toContain(en('pub.renew.banner.everyone_missing'));
        expect(shown).not.toContain(en('pub.renew.banner.missing').replace('{n}', '2'));
    });
});

describe('file for everyone', () => {
    const file = {
        kind: 'shared_sbp',
        path: '/stage/1.shared.sbp',
        exists: true,
        size_bytes: 1,
        modified_at_unix: 1_700_000_000,
    };
    function Sheet({ behind = false }: { behind?: boolean }) {
        const action = useAction((e) => ({ message: String(e), detail: '' }));
        return (
            <EveryoneFileSheet
                t={en}
                action={action}
                file={{ ...file, file_behind: behind } as never}
                onSend={() => {}}
                onMake={() => {}}
                onReplace={() => {}}
                onClose={() => {}}
            />
        );
    }

    it('is the date and two buttons: no line, no fold (the cost is on the send sheet)', async () => {
        await rig.mount(<Sheet />);
        expect(visible(body())).not.toContain(en('pub.send.everyone_line'));
        expect(btn('everyone-what')).toBeNull();
        expect(btn('everyone-send')?.textContent).toContain(en('pub.everyone.send_open'));
        expect(btn('everyone-replace')?.textContent).toContain(en('pub.everyone.replace'));
    });

    // ui-tests-E4-1: the row says "Needs a new file"; so does the sheet,
    // with Replace and no Send (a file the relay moved away from is not
    // one to hand out).
    it('a file that is behind: the mark, Replace, and no Send', async () => {
        await rig.mount(<Sheet behind />);
        const shown = visible(body());
        expect(shown).toContain(en('pub.people.badge.needs_new_file'));
        expect(shown).not.toContain(en('pub.everyone.made').split('{date}')[0]);
        expect(btn('everyone-send')).toBeNull();
        expect(btn('everyone-replace')?.textContent).toContain(en('pub.everyone.replace'));
    });
});

describe('new files for everyone', () => {
    it('the banner says the count and offers the button (floor 4), nothing else', async () => {
        await rig.mount(<RenewBanner t={en} onRenew={() => {}} text={{ key: 'pub.renew.banner.missing', n: 2 }} />);
        const shown = visible(body());
        expect(shown).toContain('2 people need a new file.');
        expect(btn('renew-banner')?.textContent).toBe(en('pub.renew.action'));
        expect(shown.trim()).toBe(`2 people need a new file.${en('pub.renew.action')}`);
    });

    it('the question names the people; no reassurance line', async () => {
        const r = (id: number, name: string) => ({
            id,
            name: `r${id}`,
            display_name: name,
            address_str: '',
            fingerprint_hex: '',
            provisioned_at_unix: 1,
            revoked_at_unix: 0,
            sbpx_path: '',
        });
        await rig.mount(
            <RenewSheet
                t={en}
                operatorId={1}
                recipients={[r(1, 'Maman'), r(2, 'Baba')]}
                hasEveryoneFile={false}
                renew={() => new Promise(() => {})}
                send={{ onOpen: () => {} }}
                onClose={() => {}}
            />,
        );
        const shown = visible(body());
        expect(shown).toContain(en('pub.renew.confirm.body').replace('{n}', '2'));
        expect(shown).toContain('Maman');
        expect(shown).not.toContain('stay removed');
        expect(shown).toContain(en('pub.renew.confirm'));
    });
});

describe('remove a relay', () => {
    it('each choice keeps its one line in view (floor 1, 2) and has no fold', async () => {
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.local.line'));
        expect(shown).toContain(en('pub.relays.destroy.server.line'));
        expect(btn('destroy-local-more')).toBeNull();
        expect(btn('destroy-server-more')).toBeNull();
        // The confirm cannot be pressed before a choice.
        expect(btn('destroy-confirm')?.getAttribute('disabled')).not.toBeNull();
    });

    it('the address and "Write this address down." are in view before any choice (floor 7)', async () => {
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        // Under the first option always, as before CALM-TEXT (PV-08).
        expect(visible(body())).toContain(en('pub.relays.destroy.write_down'));
        expect(visible(body())).toContain('203.0.113.24');
        await rig.click(btn('destroy-local'));
        expect(visible(body())).toContain(en('pub.relays.destroy.write_down'));
        expect(btn('destroy-confirm')?.getAttribute('disabled')).toBeNull();
        expect(btn('destroy-confirm')?.textContent).toBe(en('pub.relays.destroy.confirm.local'));
        // Choosing the other option does not take them away.
        await rig.click(btn('destroy-server'));
        expect(visible(body())).toContain(en('pub.relays.destroy.write_down'));
        expect(visible(body())).toContain('203.0.113.24');
    });

    it('a failed delete of the server: the other option\'s address lines go; the red line stays (lead ruling B, OE-06)', async () => {
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.reject('hetzner: 503') : new Promise(() => {}));
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(4);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.error.server'));
        expect(shown).not.toContain(en('pub.relays.destroy.write_down'));
        expect(shown).not.toContain('203.0.113.24');
        // Choosing the other option brings them back.
        await rig.click(btn('destroy-local'));
        expect(visible(body())).toContain(en('pub.relays.destroy.write_down'));
    });

    it('the result is titled by what happened; the four rows are under one closed Details', async () => {
        const report = {
            server_deleted: true,
            ssh_key_deleted: true,
            firewall_deleted: false,
            local_removed: false,
            warnings: ['hetzner: firewall in use'],
            addresses: [],
        };
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.resolve(report) : new Promise(() => {}));
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.report.ok'));
        // The relay was kept: said in view (PD2-2, floor 3).
        expect(shown).toContain(en('pub.relays.destroy.report.local_kept'));
        expect(shown).not.toContain(en('pub.relays.destroy.report.ssh_key'));
        expect(shown).not.toContain('firewall in use');
        const d = closedDetails('destroy-report-details');
        expect(d.textContent).toContain(en('pub.relays.destroy.report.ssh_key'));
        expect(d.textContent).toContain(en('pub.relays.destroy.report.leftovers'));
        expect(d.textContent).toContain('firewall in use');
        expect(body().textContent?.split(en('ui.details')).length).toBe(2);
    });

    it('a server another relay took over: said so, never "delete it at your hosting company" (§5.7)', async () => {
        const report = {
            server_deleted: false,
            ssh_key_deleted: false,
            firewall_deleted: false,
            local_removed: true,
            warnings: ['E_SERVER_REUSED: 12345 now runs another relay'],
            addresses: [],
            server_kept_reason: 'reused',
        };
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.resolve(report) : new Promise(() => {}));
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.server_reused'));
        expect(shown).toContain(en('pub.relays.destroy.report.title'));
        expect(shown).not.toContain(en('pub.relays.destroy.report.server_failed'));
        expect(shown).not.toContain(en('pub.relays.destroy.report.not_deleted'));
        expect(byAttr(body(), 'data-testid', 'destroy-server-reused')).not.toBeNull();
    });

    it('a server another relay took over, with an address that still bills: the relay is kept, no red "delete it" line', async () => {
        const report = {
            server_deleted: false,
            ssh_key_deleted: false,
            firewall_deleted: false,
            local_removed: false,
            retry_needed: true,
            warnings: [],
            addresses: [{ id: 'fip-1', ip: '203.0.113.5', released: false, code: 'release_failed' as const, error: '503' }],
            server_kept_reason: 'reused',
        };
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.resolve(report) : new Promise(() => {}));
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.server_reused'));
        expect(shown).toContain(en('pub.relays.destroy.report.local_kept'));
        expect(shown).not.toContain(en('pub.relays.destroy.report.server_failed'));
        expect(shown).toContain('203.0.113.5');
    });

    it('a server that was not deleted is the title, and the money line stays in view', async () => {
        const report = { server_deleted: false, ssh_key_deleted: false, firewall_deleted: false, local_removed: false, warnings: [] };
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.resolve(report) : new Promise(() => {}));
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.report.not_deleted'));
        expect(shown).toContain(en('pub.relays.destroy.report.server_failed'));
        expect(shown).toContain('203.0.113.24');
    });

    it('a failed delete says the server still costs money in view; the provider text is under a closed Details', async () => {
        answer.fn = (cmd) =>
            cmd === 'wizard_relay_destroy' ? Promise.reject('hetzner: delete server: 503 unavailable') : new Promise(() => {});
        await rig.mount(
            <RelayDestroySheet t={en} target={{ operatorId: 1, name: 'Family relay', where: '203.0.113.24' }} onClose={() => {}} />,
        );
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.error.server'));
        expect(shown).not.toContain('503 unavailable');
        expect(closedDetails('destroy-error-details').textContent).toContain('503 unavailable');
    });
});

describe('remove a relay whose server is gone (walk 2026-12-14)', () => {
    const gone = { operatorId: 1, name: 'Family relay', where: '203.0.113.24', serverGone: true };

    it('"Remove from Daal only" says nothing about a running server, nor its address', async () => {
        await rig.mount(<RelayDestroySheet t={en} target={gone} onClose={() => {}} />);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.local.line_gone'));
        expect(shown).not.toContain(en('pub.relays.destroy.local.line'));
        expect(shown).not.toContain('203.0.113.24');
        expect(shown).not.toContain(en('pub.relays.destroy.write_down'));
        // Chosen and confirmed: the result does not say it still costs money.
        answer.fn = (cmd) =>
            cmd === 'wizard_relay_destroy'
                ? Promise.resolve({ server_deleted: false, ssh_key_deleted: false, firewall_deleted: false, local_removed: true, warnings: [] })
                : new Promise(() => {});
        await rig.click(btn('destroy-local'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const after = visible(body());
        expect(after).toContain(en('pub.relays.destroy.report.title'));
        expect(after).toContain(en('pub.relays.destroy.local.line_gone'));
        expect(after).not.toContain(en('pub.relays.destroy.report.local_only'));
        expect(after).not.toContain('203.0.113.24');
    });

    it('a reserved address still bills: it stays, with "Write this address down."', async () => {
        await rig.mount(<RelayDestroySheet t={en} target={{ ...gone, reserved: ['198.51.100.7'] }} onClose={() => {}} />);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.local.line_gone'));
        expect(shown).toContain('198.51.100.7');
        expect(shown).toContain(en('pub.relays.destroy.write_down'));
        expect(shown).not.toContain('203.0.113.24');
        // Chosen and confirmed: the result still says the address costs
        // money, and to write it down (review of fd4dee41).
        answer.fn = (cmd) =>
            cmd === 'wizard_relay_destroy'
                ? Promise.resolve({ server_deleted: false, ssh_key_deleted: false, firewall_deleted: false, local_removed: true, warnings: [] })
                : new Promise(() => {});
        await rig.click(btn('destroy-local'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const after = visible(body());
        expect(after).toContain(en('pub.relays.destroy.report.title'));
        expect(after).toContain(en('pub.relays.destroy.local.line_gone'));
        expect(after).toContain(en('pub.relays.destroy.addr.release_failed').replace('{ip}', '198.51.100.7'));
        expect(after).toContain(en('pub.relays.destroy.write_down'));
        expect(after).not.toContain(en('pub.relays.destroy.report.local_only'));
        expect(after).not.toContain('203.0.113.24');
    });

    it('a server not known gone still says it keeps running', async () => {
        await rig.mount(<RelayDestroySheet t={en} target={{ ...gone, serverGone: false }} onClose={() => {}} />);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.local.line'));
        expect(shown).toContain('203.0.113.24');
    });

    it('"Delete the server too" on a server already gone: "already gone", never "Server deleted"', async () => {
        const report = {
            server_deleted: true,
            server_already_gone: true,
            ssh_key_deleted: true,
            firewall_deleted: true,
            local_removed: true,
            warnings: [],
            addresses: [],
        };
        answer.fn = (cmd) => (cmd === 'wizard_relay_destroy' ? Promise.resolve(report) : new Promise(() => {}));
        await rig.mount(<RelayDestroySheet t={en} target={gone} onClose={() => {}} />);
        await rig.click(btn('destroy-server'));
        await rig.click(btn('destroy-confirm'));
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.relays.destroy.report.gone'));
        expect(shown).not.toContain(en('pub.relays.destroy.report.ok'));
        const d = closedDetails('destroy-report-details');
        expect(d.textContent).toContain(en('pub.account.out.already_gone'));
    });
});

describe('a failure held in one string', () => {
    it('the sentence in view, the relay\'s own words under a closed Details', async () => {
        await rig.mount(
            <FailureSplit t={en} block={`${en('pub.fail.unreachable')}\n\nmgmt: dial tcp: i/o timeout`} dataButton="x-details" />,
        );
        const shown = visible(body());
        expect(shown).toContain(en('pub.fail.unreachable'));
        expect(shown).not.toContain('i/o timeout');
        expect(closedDetails('x-details').textContent).toContain('i/o timeout');
    });

    it('a sentence with no raw text has no fold', async () => {
        await rig.mount(<FailureSplit t={en} block={en('pub.fail.generic')} dataButton="y-details" />);
        expect(btn('y-details')).toBeNull();
    });
});

describe('send sheet', () => {
    const ways = { share: () => {}, qr: () => {}, copy: () => {}, save: () => {} };
    const words = { en_words: 'flow mighty thrifty picnic', fa_words: 'جهش سفید ملات عطر' } as never;

    it('a person\'s file: no reassurance line; the check words under the label "Check words" (OE2-10)', async () => {
        await rig.mount(<SendSheet t={en} name="Maman" ways={ways} onClose={() => {}} words={words} />);
        expect(byAttr(body(), 'data-menu-subtitle')).toBeNull();
        expect(byAttr(body(), 'data-testid', 'send-words')?.textContent).toContain(en('pub.send.words'));
        expect(en('pub.send.words')).toBe('Check words');
    });

    it('the file for everyone keeps its cost line (MUST KEEP 9)', async () => {
        await rig.mount(<SendSheet t={en} name="" everyone ways={ways} onClose={() => {}} words={null} />);
        expect(byAttr(body(), 'data-menu-subtitle')?.textContent).toBe(en('pub.send.everyone_line'));
    });
});
