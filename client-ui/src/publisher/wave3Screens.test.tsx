// Wave 3, lane 3C screens: the relay's certificate on the health card
// (CERT-90D), the older-relay line (M-NO-UPGRADE), the "Site name" sheet
// (NAME-HELLO) and Hysteria 2 among the opt-in ways (DEC-HY2).
import { useState } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import en from '../i18n/d2/d2-extra.en.json';
import uiEn from '../i18n/en.json';
import { DensityProvider } from '../design/DensityProvider';
import { CERT_FIX, certAndReleaseDetails, certDaysLeft, certHeals, certLine, healthFixture } from './relayHealth';
import type { RelayHealth } from './wizardCommands';

const answer: { fn: (cmd: string, args?: Record<string, unknown>) => Promise<unknown> } = {
    fn: () => new Promise(() => {}),
};
const calls: { cmd: string; args: unknown }[] = [];
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => {
        calls.push({ cmd, args });
        return answer.fn(cmd, args);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const EN = { ...(uiEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? `MISSING:${k}`;
const noop = () => {};
const DAY = 86400;
const NOW = 1_800_000_000;

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
    calls.length = 0;
});

/** Text outside every closed "Details": what the person sees. */
function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}

/** Open the card's one "Details" (it draws its lines only when open). */
async function openDetails(root: FakeNode) {
    await rig.click(byAttr(root, 'data-button', 'health-details'));
}

function h(over: Partial<RelayHealth> = {}): RelayHealth {
    return healthFixture({ checked_at_unix: NOW, ...over });
}

describe('the certificate line (CERT-90D)', () => {
    it('shows from 30 days left, not at 31', () => {
        expect(certLine(h({ cert_not_after_unix: NOW + 30 * DAY, cert_renews: false }), NOW)).toEqual({
            key: 'pub.health.cert.soon',
            days: 30,
        });
        expect(certLine(h({ cert_not_after_unix: NOW + 30 * DAY + 1, cert_renews: false }), NOW)).toBeNull();
        expect(certDaysLeft(NOW + 30 * DAY + 1, NOW)).toBe(31);
    });

    it('says "within a day" for the last day and "has ended" after', () => {
        expect(certLine(h({ cert_not_after_unix: NOW + 3600 }), NOW)?.key).toBe('pub.health.cert.soon.one');
        // W3-3C-R2: three hours left is not "tomorrow". The count is
        // rounded up, so every line that shows it says "within".
        expect(certLine(h({ cert_not_after_unix: NOW + 3 * 3600, cert_renews: false }), NOW)?.key).toBe('pub.health.cert.soon.one');
        expect(EN['pub.health.cert.soon.one']).not.toMatch(/tomorrow/i);
        expect(EN['pub.health.cert.soon.one']).toMatch(/within a day/);
        // 25 hours left counts as 2: "within 2 days" is true, "in 2 days" was not.
        expect(certLine(h({ cert_not_after_unix: NOW + 25 * 3600, cert_renews: false }), NOW)).toEqual({ key: 'pub.health.cert.soon', days: 2 });
        expect(EN['pub.health.cert.soon']).toMatch(/within \{days\} days/);
        expect(certLine(h({ cert_not_after_unix: NOW }), NOW)?.key).toBe('pub.health.cert.ended');
        // A relay that says it renews and did not is worth saying too.
        expect(certLine(h({ cert_not_after_unix: NOW - DAY, cert_renews: true }), NOW)?.key).toBe('pub.health.cert.ended');
    });

    it('a relay that renews it: nothing until 20 days left, when its renewal has failed (W3-3C-R7)', () => {
        expect(certLine(h({ cert_not_after_unix: NOW + 25 * DAY, cert_renews: true }), NOW)).toBeNull();
        expect(certLine(h({ cert_not_after_unix: NOW + 20 * DAY + 1, cert_renews: true }), NOW)).toBeNull();
        expect(certLine(h({ cert_not_after_unix: NOW + 20 * DAY, cert_renews: true }), NOW)).toEqual({
            key: 'pub.health.cert.soon',
            days: 20,
        });
        expect(certLine(h({ cert_not_after_unix: NOW + 5 * DAY, cert_renews: true }), NOW)?.key).toBe('pub.health.cert.soon');
        // Details then does not say it renews by itself.
        expect(certAndReleaseDetails(h({ cert_not_after_unix: NOW + 5 * DAY, cert_renews: true }), NOW).map((d) => d.key)).not.toContain(
            'pub.health.cert.renews',
        );
    });

    it('says nothing for a check that did not see it', () => {
        // An older shell or helper: the member is absent.
        expect(certLine(h(), NOW)).toBeNull();
        expect(certLine(h({ cert_not_after_unix: null }), NOW)).toBeNull();
        expect(certLine(h({ cert_not_after_unix: 0 }), NOW)).toBeNull();
        expect(certLine(null, NOW)).toBeNull();
    });

    it('Details: what happens, days left, renews; the fix line follows the probe outcome', () => {
        const soon = h({ cert_not_after_unix: NOW + 10 * DAY, cert_renews: false });
        // The days left are on the card already: Details does not repeat them (W3-3C-R7).
        expect(certAndReleaseDetails(soon, NOW, 'disguise').map((d) => d.key)).toEqual(['pub.health.cert.fix_detail']);
        expect(certAndReleaseDetails(soon, NOW, 'new_file')[0].key).toBe('pub.health.cert.new_file_detail');
        const renews = h({ cert_not_after_unix: NOW + 80 * DAY, cert_renews: true });
        expect(certAndReleaseDetails(renews, NOW)).toEqual([
            { key: 'pub.health.cert.left', n: 80 },
            { key: 'pub.health.cert.renews' },
        ]);
        expect(certAndReleaseDetails(h(), NOW)).toEqual([]);
    });
});

describe('an older relay (M-NO-UPGRADE)', () => {
    it('is one quiet Details line, only when the check says older', () => {
        expect(certAndReleaseDetails(h({ relay_older: true }), NOW).map((d) => d.key)).toEqual([
            'pub.health.release.older',
            'pub.health.release.older_detail',
        ]);
        expect(certAndReleaseDetails(h({ relay_older: false }), NOW)).toEqual([]);
        expect(certAndReleaseDetails(h({ relay_older: null }), NOW)).toEqual([]);
    });
});

describe('the health card', () => {
    const draw = async (
        health: RelayHealth,
        extra: { onCertFix?: () => void; certFix?: 'disguise' | 'new_file'; certHeals?: boolean } = {},
    ) => {
        const { HealthPanel } = await import('./HealthPanel');
        return rig.mount(
            <DensityProvider>
                <HealthPanel t={t} health={health} busy={false} failed={null} now={NOW} onCheck={noop} {...extra} />
            </DensityProvider>,
        );
    };

    it('a working relay with a certificate ending soon: the line and "Change the disguise" are on the card', async () => {
        const fix = vi.fn();
        const m = await draw(h({ cert_not_after_unix: NOW + 12 * DAY, cert_renews: false }), {
            onCertFix: fix,
            certFix: 'disguise',
            certHeals: true,
        });
        const line = EN['pub.health.cert.soon'].replace('{days}', '12');
        expect(visible(m.container)).toContain(line);
        expect(visible(m.container)).toContain(EN['pub.relays.status.working']);
        const b = byAttr(m.container, 'data-button', 'cert-fix');
        expect(b?.textContent).toBe(EN['pub.danger.rotate_tls.title']);
        await rig.click(b);
        expect(fix).toHaveBeenCalledTimes(1);
        // Why, and how long, wait under Details.
        expect(m.container.textContent).not.toContain(EN['pub.health.cert.fix_detail']);
        await openDetails(m.container);
        expect(m.container.textContent).toContain(EN['pub.health.cert.fix_detail']);
        expect(m.container.textContent).not.toContain(EN['pub.health.cert.left'].replace('{days}', '12'));
    });

    it('files that cannot update themselves: no button, and Details still names the disguise change (W3-3C-R3, W3-REP-APP-1)', async () => {
        const m = await draw(h({ cert_not_after_unix: NOW + 12 * DAY, cert_renews: false }), {
            onCertFix: noop,
            certFix: 'disguise',
            certHeals: false,
        });
        expect(visible(m.container)).toContain(EN['pub.health.cert.soon'].replace('{days}', '12'));
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeNull();
        await openDetails(m.container);
        // Under outcome A a new file carries the same certificate: never
        // offer it as the fix.
        expect(m.container.textContent).toContain(EN['pub.health.cert.fix_detail']);
        expect(m.container.textContent).not.toContain(EN['pub.health.cert.new_file_detail']);
        // The default is the safe one: no button unless the page says files heal.
        const d = await draw(h({ cert_not_after_unix: NOW + 12 * DAY, cert_renews: false }), { onCertFix: noop, certFix: 'disguise' });
        expect(byAttr(d.container, 'data-button', 'cert-fix')).toBeNull();
    });

    it('the ended state without the button: Details names the disguise change, not a new file (W3-REP-APP-1)', async () => {
        const m = await draw(h({ cert_not_after_unix: NOW - DAY, cert_renews: false }), {
            onCertFix: noop,
            certFix: 'disguise',
            certHeals: false,
        });
        expect(visible(m.container)).toContain(EN['pub.health.cert.ended']);
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeNull();
        await openDetails(m.container);
        expect(m.container.textContent).toContain(EN['pub.health.cert.fix_detail']);
        expect(m.container.textContent).not.toContain(EN['pub.health.cert.new_file_detail']);
    });

    it('the button shows where the disguise confirm says nobody needs a new file (W3-REP-APP-1)', () => {
        expect(certHeals(2, null, 5, false)).toBe(true);
        expect(certHeals(0, 'nobody', 5, false)).toBe(true);
        // No live people and no file for everyone: the confirm says only
        // "No people on this relay yet."
        expect(certHeals(0, null, 0, false)).toBe(true);
        expect(certHeals(0, 'none', 0, false)).toBe(true);
        // People who would lose the main way, or a list not read yet.
        expect(certHeals(0, null, 3, false)).toBe(false);
        expect(certHeals(0, 'known', 3, false)).toBe(false);
        expect(certHeals(0, 'ceiling', 3, false)).toBe(false);
        expect(certHeals(0, null, null, false)).toBe(false);
        // No people, but a file for everyone that needs replacing, or
        // files not read yet (W3-LAST-APP-1).
        expect(certHeals(0, null, 0, true)).toBe(false);
        expect(certHeals(0, 'none', 0, true)).toBe(false);
        expect(certHeals(0, null, 0, null)).toBe(false);
        // A note that covers everyone does not heal the file for everyone (REV-1).
        expect(certHeals(0, 'nobody', 5, true)).toBe(false);
        expect(certHeals(0, 'nobody', 5, null)).toBe(false);
        // A refresh address in the pack heals everything.
        expect(certHeals(2, null, 5, true)).toBe(true);
    });

    it('outcome B: no button, and Details says people need a new file', async () => {
        const m = await draw(h({ cert_not_after_unix: NOW - DAY, cert_renews: false }), { onCertFix: noop, certFix: 'new_file' });
        expect(visible(m.container)).toContain(EN['pub.health.cert.ended']);
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeNull();
        await openDetails(m.container);
        expect(m.container.textContent).toContain(EN['pub.health.cert.new_file_detail']);
    });

    it('nothing on the card for a relay that renews, or far from its date, or an older check', async () => {
        for (const health of [
            h({ cert_not_after_unix: NOW + 25 * DAY, cert_renews: true }),
            h({ cert_not_after_unix: NOW + 60 * DAY, cert_renews: false }),
            h(),
        ]) {
            const { HealthPanel } = await import('./HealthPanel');
            const html = renderToStaticMarkup(
                <DensityProvider>
                    <HealthPanel t={t} health={health} busy={false} failed={null} now={NOW} onCheck={noop} onCertFix={noop} certHeals />
                </DensityProvider>,
            );
            expect(html).not.toContain('data-testid="health-cert"');
            expect(html).not.toContain('data-button="cert-fix"');
        }
    });

    it('an older relay: the line is inside Details, never on the card', async () => {
        const m = await draw(h({ relay_older: true }));
        expect(m.container.textContent).not.toContain(EN['pub.health.release.older']);
        await openDetails(m.container);
        expect(m.container.textContent).toContain(EN['pub.health.release.older']);
        expect(m.container.textContent).toContain(EN['pub.health.release.older_detail']);
        const plain = await draw(h({ relay_older: false }));
        await openDetails(plain.container);
        expect(plain.container.textContent).not.toContain(EN['pub.health.release.older']);
    });

    it('ships with the outcome the rig probe decides (CERT-ANCHOR)', () => {
        expect(['disguise', 'new_file']).toContain(CERT_FIX);
    });
});

describe('the Site name sheet (NAME-HELLO)', () => {
    const shell = (fail: string | null = null, over: Record<string, unknown> = {}) => {
        answer.fn = (cmd, args) => {
            if (cmd !== 'wizard_set_hello_name') return new Promise(() => {});
            if (fail) return Promise.reject(fail);
            return Promise.resolve({ operator_id: 7, on: args?.on, resigned: true, refresh_note_published: false, ...over });
        };
    };
    const mount = async (on: boolean, onChanged = noop) => {
        const { SiteNameSheet } = await import('./SiteNameSheet');
        return rig.mount(<SiteNameSheet t={t} operatorId={7} on={on} onClose={noop} onChanged={onChanged} />);
    };

    it('on: the line says when to turn it off, and "Turn off"; the update went out: people get it with their next update', async () => {
        shell(null, { refresh_note_published: true, prior_pack_had_refresh_addresses: true });
        const changed = vi.fn();
        const m = await mount(true, changed);
        // W3-3C-R8: the visible line says when the switch is for.
        expect(visible(m.container)).toContain(EN['pub.sitename.detail']);
        expect(visible(m.container)).not.toContain(EN['pub.sitename.on']);
        const off = byAttr(m.container, 'data-button', 'site-name-off');
        expect(off?.textContent).toBe(EN['pub.sitename.turn_off']);
        await rig.click(off);
        await rig.settle(4);
        expect(calls.find((c) => c.cmd === 'wizard_set_hello_name')?.args).toEqual({ operatorId: 7, on: false });
        expect(visible(m.container)).toContain(EN['pub.sitename.off']);
        expect(byAttr(m.container, 'data-testid', 'site-name-done')?.textContent).toBe(EN['pub.sitename.done']);
        expect(byAttr(m.container, 'data-testid', 'site-name-why')).toBeNull();
        expect(byAttr(m.container, 'data-button', 'site-name-on')?.textContent).toBe(EN['pub.sitename.turn_on']);
        expect(changed).toHaveBeenCalledTimes(1);
    });

    it('no update went out: never "people get it", and the reason (W3-3C-R1)', async () => {
        // Files that cannot update themselves.
        shell();
        const m = await mount(true);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(visible(m.container)).not.toContain(EN['pub.sitename.done']);
        expect(byAttr(m.container, 'data-testid', 'site-name-done')?.textContent).toBe(EN['pub.sitename.changed']);
        expect(byAttr(m.container, 'data-testid', 'site-name-why')?.textContent).toBe(
            EN['pub.danger.rotate_tls.done.why.no_refresh_address'],
        );
        await rig.unmountAll();

        // The update was tried and did not go out.
        shell(null, { prior_pack_had_refresh_addresses: true, refresh_note_problem_code: 'mirrors_short' });
        const n = await mount(true);
        await rig.click(byAttr(n.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(visible(n.container)).not.toContain(EN['pub.sitename.done']);
        expect(byAttr(n.container, 'data-testid', 'site-name-why')?.textContent).toBe(
            EN['pub.danger.rotate_tls.done.why.note_not_published'],
        );
        await rig.unmountAll();

        // No pack yet: nothing to send, "Changed." alone.
        shell(null, { resigned: false });
        const o = await mount(true);
        await rig.click(byAttr(o.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(byAttr(o.container, 'data-testid', 'site-name-done')?.textContent).toBe(EN['pub.sitename.changed']);
        expect(byAttr(o.container, 'data-testid', 'site-name-why')).toBeNull();
    });

    it('off: "Turn on" asks for on', async () => {
        shell();
        const m = await mount(false);
        expect(visible(m.container)).toContain(EN['pub.sitename.off']);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-on'));
        await rig.settle(4);
        expect(calls.find((c) => c.cmd === 'wizard_set_hello_name')?.args).toEqual({ operatorId: 7, on: true });
        expect(visible(m.container)).toContain(EN['pub.sitename.detail']);
    });

    it('a failure: "Not changed", the switch as it was, the raw text in Details only', async () => {
        shell('bind-and-sign: write pack: no space left on device');
        const m = await mount(true);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(byAttr(m.container, 'data-testid', 'site-name-failed')?.textContent).toBe(EN['pub.sitename.failed']);
        expect(visible(m.container)).toContain(EN['pub.sitename.detail']);
        expect(visible(m.container)).not.toContain('no space left');
        expect(byAttr(m.container, 'data-testid', 'site-name-done')).toBeNull();
    });

    it('a failure after the signature was recorded: the list is read again and the sheet follows it (W3-3C-R5)', async () => {
        shell('bind-and-sign: write pack: no space left on device');
        const { SiteNameSheet } = await import('./SiteNameSheet');
        const reloads = vi.fn();
        // The relay list as the page reads it after the failure: the
        // wizard kept the change.
        function Page() {
            const [on, setOn] = useState(true);
            return (
                <SiteNameSheet
                    t={t}
                    operatorId={7}
                    on={on}
                    onClose={noop}
                    onChanged={() => {
                        reloads();
                        setOn(false);
                    }}
                />
            );
        }
        const m = await rig.mount(<Page />);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(reloads).toHaveBeenCalledTimes(1);
        expect(byAttr(m.container, 'data-testid', 'site-name-sheet')?.getAttribute('data-on')).toBe('0');
        expect(visible(m.container)).toContain(EN['pub.sitename.off']);
        // "Not changed" would be false now.
        expect(byAttr(m.container, 'data-testid', 'site-name-failed')).toBeNull();
        expect(byAttr(m.container, 'data-testid', 'site-name-done')?.textContent).toBe(EN['pub.sitename.changed']);
        expect(byAttr(m.container, 'data-button', 'site-name-on')).toBeTruthy();
    });

    it('a failure that changed nothing: the list is read again too, the switch stays', async () => {
        shell('bind-and-sign: write pack: no space left on device');
        const changed = vi.fn();
        const m = await mount(true, changed);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        expect(changed).toHaveBeenCalledTimes(1);
        expect(byAttr(m.container, 'data-testid', 'site-name-sheet')?.getAttribute('data-on')).toBe('1');
        expect(byAttr(m.container, 'data-testid', 'site-name-failed')?.textContent).toBe(EN['pub.sitename.failed']);
    });

    it('a cause the app knows keeps its own sentence (here: the relay did not answer)', async () => {
        shell('bind-and-sign: relay-identity: i/o timeout');
        const m = await mount(true);
        await rig.click(byAttr(m.container, 'data-button', 'site-name-off'));
        await rig.settle(4);
        const line = byAttr(m.container, 'data-testid', 'site-name-failed')?.textContent ?? '';
        expect(line).not.toBe('');
        expect(line).not.toContain('i/o timeout');
        expect(visible(m.container)).toContain(EN['pub.sitename.detail']);
    });
});

describe('the relay page', () => {
    const OP = {
        id: 7,
        status: 'provisioned',
        provider: 'hetzner',
        region: 'fsn1',
        server_type: 'cx22',
        publisher_pub_hex: 'aa',
        created_at_unix: 1,
        nickname: 'Bahar',
        public_ip: '203.0.113.7',
        public_ipv6: '',
        server_id: '9',
        helper_ip: '198.51.100.2',
        last_provisioned_at_unix: 1,
        decommissioned_at_unix: 0,
        has_signed_sbp: true,
        signed_sbp_at_unix: 1,
        live_recipient_count: 0,
        total_recipient_count: 0,
        floating_ip_id: '',
        can_reserve_address: true,
        toolbox_profile: 'iran-default',
        served_families: [],
        people_needing_renewal: 0,
    };
    const page = async (
        op: Record<string, unknown>,
        health?: RelayHealth,
        mirrors: string[] = [],
        people: unknown[] = [],
        files: unknown[] = [],
    ) => {
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_artifacts':
                    return Promise.resolve(files);
                case 'wizard_freshness_status':
                    return Promise.resolve({
                        endpoints: [],
                        distinct_providers: 0,
                        min_mirrors: 2,
                        pack_url: '',
                        mirrors_in_pack: mirrors,
                        pack_signed_at_unix: 0,
                    });
                case 'wizard_list_operators':
                    return Promise.resolve([op]);
                case 'wizard_recipient_list':
                    return Promise.resolve(people);
                case 'wizard_addons_list':
                    return Promise.resolve([]);
                case 'wizard_get_helper_ip':
                    return Promise.resolve('198.51.100.2');
                case 'wizard_relay_health':
                    return health ? Promise.resolve(health) : new Promise(() => {});
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={t} operatorId={7} onBack={noop} />);
        await rig.settle(8);
        return m;
    };

    it('"Site name…" is in the menu only for a relay built with a site name', async () => {
        const without = await page(OP);
        await rig.click(byAttr(without.container, 'data-button', 'relay-more'));
        expect(byAttr(without.container, 'data-button', 'keep')).toBeTruthy();
        expect(byAttr(without.container, 'data-button', 'site-name')).toBeNull();
        await rig.unmountAll();

        const m = await page({ ...OP, has_site_name: true, hello_name_on: false });
        await rig.click(byAttr(m.container, 'data-button', 'relay-more'));
        const item = byAttr(m.container, 'data-button', 'site-name');
        expect(item?.textContent).toContain(EN['pub.more.sitename']);
        await rig.click(item);
        await rig.settle(2);
        const sheet = byAttr(m.container, 'data-testid', 'site-name-sheet');
        expect(sheet?.getAttribute('data-on')).toBe('0');
        expect(sheet?.textContent).toContain(EN['pub.sitename.off']);
    });

    const PERSON = {
        id: 1,
        name: 'p1',
        display_name: 'Sara',
        address_str: '',
        fingerprint_hex: '',
        provisioned_at_unix: 1,
        revoked_at_unix: 0,
        sbpx_path: '',
    };

    it('files that cannot update themselves: the certificate line has no button (W3-3C-R3)', async () => {
        const health = healthFixture({ operator_id: 7, cert_not_after_unix: Math.floor(Date.now() / 1000) + 5 * DAY, cert_renews: false });
        const m = await page(OP, health, [], [PERSON]);
        expect(byAttr(m.container, 'data-testid', 'health-cert')).toBeTruthy();
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeNull();
    });

    it('a relay with no people yet: the certificate line has the button (W3-REP-APP-1)', async () => {
        if (CERT_FIX !== 'disguise') return;
        const health = healthFixture({ operator_id: 7, cert_not_after_unix: Math.floor(Date.now() / 1000) + 5 * DAY, cert_renews: false });
        const m = await page(OP, health);
        expect(byAttr(m.container, 'data-testid', 'health-cert')).toBeTruthy();
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeTruthy();
    });

    it('no people yet but a file for everyone: no button, the confirm would ask for a new file (W3-LAST-APP-1)', async () => {
        const health = healthFixture({ operator_id: 7, cert_not_after_unix: Math.floor(Date.now() / 1000) + 5 * DAY, cert_renews: false });
        const everyone = {
            kind: 'shared_sbp',
            path: '/x/shared.sbp',
            exists: true,
            size_bytes: 10,
            modified_at_unix: 1,
            recipient_id: null,
            recipient_label: '',
        };
        const m = await page(OP, health, [], [], [everyone]);
        expect(byAttr(m.container, 'data-testid', 'health-cert')).toBeTruthy();
        expect(byAttr(m.container, 'data-button', 'cert-fix')).toBeNull();
    });

    it('the certificate button opens the disguise change when files update themselves', async () => {
        if (CERT_FIX !== 'disguise') return;
        const health = healthFixture({ operator_id: 7, cert_not_after_unix: Math.floor(Date.now() / 1000) + 5 * DAY, cert_renews: false });
        const m = await page(OP, health, ['https://notes.example.org/freshness.json']);
        const b = byAttr(m.container, 'data-button', 'cert-fix');
        expect(b).toBeTruthy();
        await rig.click(b);
        await rig.settle(4);
        // The same confirm sheet as the Danger zone's, which reads the
        // GitHub row again as it opens (REV2-9).
        expect(byAttr(m.container, 'data-testid', 'rotate-tls-body')).toBeTruthy();
        expect(calls.filter((c) => c.cmd === 'wizard_addons_list').length).toBeGreaterThan(0);
    });
});
