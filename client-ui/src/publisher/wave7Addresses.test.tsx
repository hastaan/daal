// Wave 7 L3: one address dead while the relay answers on another (F19),
// the delete sheet's addresses (F20), the list's health (F10) and raw
// limit lines out of Details (F1).
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import fa from '../i18n/d2/d2-extra.fa.json';
import uiEn from '../i18n/en.json';
import { DensityProvider } from '../design/DensityProvider';
import { AddressErrors, AddressLines } from './DestroyAddresses';
import { HealthPanel, failingLines } from './HealthPanel';
import { destroyAddressesOf } from './RelayListPage';
import {
    checkHealth,
    forgetRememberedHealth,
    healthFixture,
    healthLines,
    rememberedHealth,
    renderLine,
} from './relayHealth';
import type { AddressOutcome, RelayHealth } from './wizardCommands';
import healthPanelSource from './HealthPanel.tsx?raw';
import pageSource from './PublisherRecipientsPage.tsx?raw';
import listSource from './RelayListPage.tsx?raw';
import rebuildSource from './RelayRebuild.tsx?raw';

const EN = { ...(uiEn as Record<string, string>), ...(en as Record<string, string>) };
const FA = fa as Record<string, string>;
const t = (k: string) => EN[k] ?? `MISSING:${k}`;

describe('F19: one address dead, the relay answers on another', () => {
    const inUseDead = healthFixture({
        overall: 'not_working',
        address_problem: 'in_use_dead',
        dead_address: '203.0.113.50',
        ways: [
            { family: 'vless-reality', state: 'no_answer' },
            { family: 'websocket-tls', state: 'no_answer' },
        ],
    });

    it('the address line comes first and names the dead address, LTR', () => {
        const lines = healthLines(t, inUseDead);
        expect(lines[0].key).toBe('pub.health.addr.in_use_dead');
        const text = renderLine(t, lines[0]);
        expect(text).toContain('⁦203.0.113.50⁩');
        expect(text).not.toContain('{ip}');
    });

    it('the ways that do not answer on it stay under Details, not on the card', () => {
        const card = failingLines(healthLines(t, inUseDead));
        expect(card.map((l) => l.key)).toEqual(['pub.health.addr.in_use_dead']);
        // Details keeps each way.
        expect(healthLines(t, inUseDead).filter((l) => l.key === 'pub.health.way.no_answer')).toHaveLength(2);
    });

    it('another server on the address people dial: named first, serious, never hidden in Details', () => {
        const h = healthFixture({ overall: 'not_working', address_problem: 'in_use_wrong_server', dead_address: '203.0.113.50' });
        const card = failingLines(healthLines(t, h));
        expect(card[0].key).toBe('pub.health.addr.in_use_wrong_server');
        expect(card[0].serious).toBe(true);
        expect(renderLine(t, card[0])).toContain('⁦203.0.113.50⁩');
        expect(FA['pub.health.addr.in_use_wrong_server']).toContain('{ip}');
    });

    it('a dead standby: one line, never its address', () => {
        const h = healthFixture({ overall: 'partly', address_problem: 'standby_dead', dead_address: null });
        const lines = failingLines(healthLines(t, h));
        expect(lines.map((l) => l.key)).toEqual(['pub.health.addr.standby_dead']);
        expect(renderLine(t, lines[0])).toBe(EN['pub.health.addr.standby_dead']);
    });

    it('an older shell (no address fields) draws what it drew before', () => {
        const h = healthFixture({ overall: 'partly', ways: [{ family: 'naive', state: 'no_answer' }] });
        expect(healthLines(t, h).some((l) => l.key.startsWith('pub.health.addr.'))).toBe(false);
        expect(failingLines(healthLines(t, h)).map((l) => l.key)).toEqual(['pub.health.way.no_answer']);
    });

    it('both keys are in both catalogs', () => {
        for (const k of ['pub.health.addr.in_use_dead', 'pub.health.addr.standby_dead']) {
            expect(EN[k]).toBeTruthy();
            expect(FA[k]).toBeTruthy();
        }
        expect(EN['pub.health.addr.in_use_dead']).toContain('{ip}');
        expect(FA['pub.health.addr.in_use_dead']).toContain('{ip}');
    });
});

describe('F19: only the "Check now" press may contact the standby', () => {
    it('an automatic check, and its forced re-run after a re-detected address, never ask for the standby', async () => {
        const stale = healthFixture({ management: 'no_answer', management_reason: 'address_may_have_changed' });
        const calls: unknown[][] = [];
        const deps = {
            relayHealth: async (...a: [number, boolean, boolean?]) => {
                calls.push(a);
                return stale;
            },
            storedHelperIp: async () => '203.0.113.50',
            reAllowlist: async () => '198.51.100.1',
            withHelperIp: <T,>(_op: number, fn: () => Promise<T>) => fn(),
        };
        await checkHealth(7, false, deps);
        expect(calls).toEqual([
            [7, false, false],
            [7, true, false],
        ]);
        calls.length = 0;
        await checkHealth(7, true, deps, true);
        expect(calls).toEqual([
            [7, true, true],
            [7, true, true],
        ]);
    });

    it('the page sets it from the panel button alone, never from force', () => {
        expect(pageSource).toContain('onCheck={() => void runHealth(true, true)}');
        expect(pageSource).toContain('checkHealth(operatorId, force, undefined, checkNow)');
        // The re-checks after a revoke, a rename or a rebuild stay plain.
        expect(pageSource.match(/runHealth\(true, true\)/g)).toHaveLength(1);
    });
});

describe('F1: no raw limit tokens in Details', () => {
    it('a pre-wave-7 shell\'s "limit:" lines are not drawn', () => {
        expect(healthPanelSource).toContain("!d.startsWith('limit: ')");
        const h: RelayHealth = healthFixture({ details: ['limit: udp_not_tested', 'address 203.0.113.9 (in_use): management answers'] });
        const html = renderToStaticMarkup(
            <DensityProvider>
                <HealthPanel t={t} health={h} busy={false} failed={null} now={h.checked_at_unix} onCheck={() => {}} />
            </DensityProvider>,
        );
        expect(html).not.toContain('udp_not_tested');
    });
});

describe('F10: the list reads the last result any screen had', () => {
    beforeEach(() => forgetRememberedHealth());

    it('checkHealth remembers its result per relay; an older result never replaces a newer one', async () => {
        const fresh = healthFixture({ operator_id: 7, checked_at_unix: 2000 });
        const deps = {
            relayHealth: async () => fresh,
            storedHelperIp: async () => null,
            reAllowlist: async () => null,
            withHelperIp: <T,>(_op: number, fn: () => Promise<T>) => fn(),
        };
        expect(rememberedHealth(7)).toBeNull();
        await checkHealth(7, false, deps);
        expect(rememberedHealth(7)?.overall).toBe('working');
        const older = healthFixture({ operator_id: 7, checked_at_unix: 1000, overall: 'not_working' });
        await checkHealth(7, false, { ...deps, relayHealth: async () => older });
        expect(rememberedHealth(7)?.checked_at_unix).toBe(2000);
    });

    it('the list falls back to it until its own check lands', () => {
        expect(listSource).toContain('health[op.id] ?? rememberedHealth(op.id)');
    });
});

describe('F20: the delete sheet never calls a reserved address the server', () => {
    const base = { public_ip: '203.0.113.50', public_ipv6: '', server_id: '123', floating_ip_id: '' };

    it('no floating IP: the server is public_ip, nothing reserved', () => {
        expect(destroyAddressesOf(base)).toEqual({ where: '203.0.113.50', reserved: [] });
    });

    it('on a floating IP: the server by its own IPv4, the floating IP as reserved', () => {
        const r = destroyAddressesOf({ ...base, floating_ip_id: '77', server_ipv4: '203.0.113.10' });
        expect(r).toEqual({ where: '203.0.113.10', reserved: ['203.0.113.50'] });
    });

    it('a record from before wave 7 (no server_ipv4): the server id, never the reserved address', () => {
        const r = destroyAddressesOf({ ...base, floating_ip_id: '77' });
        expect(r.where).toBe('123');
        expect(r.reserved).toEqual(['203.0.113.50']);
    });

    it('kept old addresses are listed as given back too, once', () => {
        const r = destroyAddressesOf({
            ...base,
            floating_ip_id: '77',
            server_ipv4: '203.0.113.10',
            kept_addresses: [
                { ip: '203.0.113.60', fip_id: '80', kept: 'not_told' },
                { ip: '203.0.113.50', fip_id: '77', kept: 'standby_switch' },
            ] as never,
        });
        expect(r.reserved).toEqual(['203.0.113.50', '203.0.113.60']);
    });

    it('the relay page uses the same rule', () => {
        expect(pageSource).toContain('destroyAddressesOf(operator)');
        expect(listSource).toContain('pub.relays.destroy.gives_back');
        expect(listSource).toContain('pub.relays.destroy.reserved');
        for (const k of ['pub.relays.destroy.reserved', 'pub.relays.destroy.gives_back']) {
            expect(EN[k]).toBeTruthy();
            expect(FA[k]).toBeTruthy();
        }
    });

    const failed: AddressOutcome[] = [
        { id: '77', ip: '203.0.113.50', released: false, code: 'release_failed', error: 'the hosting company was still busy with this address (locked)' },
        { id: '78', ip: '203.0.113.51', released: true, code: 'released', error: '' },
    ];

    it('each address not given back shows the provider text, verbatim and LTR', () => {
        const html = renderToStaticMarkup(<AddressErrors addresses={failed} />);
        expect(html).toContain('dir="ltr"');
        expect(html).toContain('203.0.113.50: the hosting company was still busy with this address (locked)');
        expect(html).not.toContain('203.0.113.51');
        expect(renderToStaticMarkup(<AddressErrors addresses={[failed[1]]} />)).toBe('');
    });

    it('AddressLines puts it in a Details fold of its own unless the screen has one', () => {
        const own = renderToStaticMarkup(
            <DensityProvider>
                <AddressLines t={t} addresses={failed} onRetry={() => {}} />
            </DensityProvider>,
        );
        expect(own).toContain('data-button="destroy-address-details"');
        const none = renderToStaticMarkup(<AddressLines t={t} addresses={failed} onRetry={() => {}} errorsInDetails={false} />);
        expect(none).not.toContain('destroy-address-details');
        // The line itself never carries the provider text.
        expect(none).not.toContain('locked');
    });
});

describe('REBUILD-AUTO-RETRY and HELPER-IP-IN-UNDONE on the relay page', () => {
    it('the rebuild and the disguise change are never run twice by themselves', () => {
        expect(rebuildSource).toContain('{ autoRetry: false }');
        const tls = pageSource.slice(pageSource.indexOf('const onRotateTlsConfirm'));
        expect(tls.slice(0, tls.indexOf('reloadArtifacts, reloadOperator, runMgmt]'))).toContain('{ autoRetry: false }');
    });

    it('the repair card opens on the inner code of an undone address move', () => {
        expect(pageSource).toContain('if (helperIpCode(e) !== null)');
    });
});
