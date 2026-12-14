// Server visibility, the pure rules (spec §6.1, §6.3, §10): the place
// line per place with its desktop twin, the sort, totals per currency,
// the Delete rule, the reminder line and the delete confirm.
import { describe, expect, it } from 'vitest';
import { translate } from '../lib/i18n';
import sharedEn from '../i18n/d2/d2-extra.en.json';
import uiEn from '../i18n/en.json';
import {
    PLACE_KEYS,
    canDeleteLeftover,
    canDeleteRow,
    confirmLines,
    confirmTitle,
    deleteResultKey,
    leftoverKindKey,
    placeKey,
    placeLine,
    priceLine,
    providerLabel,
    reminderText,
    serverRowFixture as row,
    serversAccountFixture as account,
    sortServers,
    totalLine,
    totalsByCurrency,
} from './serversView';
import type { LeftoverRow, ServerPlace } from './wizardCommands';

const t = (k: string) => translate('en', k);
const fa = (k: string) => translate('fa', k);
const iso = (v: string) => `⁨${v}⁩`;

describe('placeKey', () => {
    it.each<[ServerPlace, string]>([
        ['here', 'pub.servers.place.here'],
        ['here_setup', 'pub.servers.place.setup'],
        ['this_setup', 'pub.servers.place.this_setup'],
        ['here_spare', 'pub.servers.place.here_spare'],
        ['spare', 'pub.servers.place.spare'],
        ['daal_elsewhere', 'pub.servers.place.elsewhere'],
        ['not_daal', 'pub.servers.place.not_daal'],
        ['deleting', 'pub.servers.place.deleting'],
        ['unknown', 'pub.servers.place.unknown'],
    ])('%s → %s', (place, key) => {
        expect(placeKey({ place })).toBe(key);
        expect(PLACE_KEYS).toContain(key);
    });

    it('every place has English and a Persian stand-in; "this phone" lines have a desktop twin', () => {
        for (const k of PLACE_KEYS) {
            expect(t(k), k).not.toBe(k);
            expect(fa(k), k).not.toBe(k);
        }
        for (const k of ['here', 'setup', 'elsewhere', 'unknown']) {
            expect(t(`pub.servers.place.${k}`)).toMatch(/this phone/);
            expect(t(`pub.servers.place.${k}_desktop`)).toMatch(/this computer/);
        }
    });

    it('fills the relay, falling back to its number', () => {
        expect(placeLine(t, row({ place: 'here', relay_id: 7, relay_name: 'Family' }))).toBe(`${iso('Family')} on this phone`);
        expect(placeLine(t, row({ place: 'spare', relay_id: 7, relay_name: '' }))).toBe(`Second server for ${iso('#7')}`);
        expect(placeLine(t, row({ place: 'not_daal' }))).toBe('Not made by Daal');
    });
});

describe('sortServers', () => {
    it('relays here first by name, then the rest newest first; the input is untouched', () => {
        const rows = [
            row({ id: 'old', created_unix: 100 }),
            row({ id: 'b', place: 'here', relay_id: 2, relay_name: 'Beta' }),
            row({ id: 'new', created_unix: 300 }),
            row({ id: 'a', place: 'here_setup', relay_id: 1, relay_name: 'Alpha' }),
            row({ id: 'mid', place: 'daal_elsewhere', created_unix: 200 }),
            row({ id: 'draft', place: 'this_setup', relay_id: 3, relay_name: 'Gamma' }),
            row({ id: 'spare', place: 'here_spare', relay_id: 2, relay_name: 'Beta' }),
        ];
        const before = rows.map((r) => r.id);
        expect(sortServers(rows).map((r) => r.id)).toEqual(['a', 'b', 'spare', 'draft', 'new', 'mid', 'old']);
        expect(rows.map((r) => r.id)).toEqual(before);
    });
});

describe('totalsByCurrency', () => {
    const tot = (o: Partial<ReturnType<typeof account>['totals']>) => ({
        currency: 'EUR',
        all_cents: 0,
        all_unknown: 0,
        not_here_cents: 0,
        not_here_count: 0,
        not_here_unknown: 0,
        ...o,
    });

    it('adds up per currency, marks a floor when a price was unknown', () => {
        const accounts = [
            account({ account_key: 'hetzner:acct', totals: tot({ all_cents: 918, not_here_cents: 459, not_here_count: 1 }) }),
            account({ account_key: 'hetzner:r9', totals: tot({ all_cents: 100, all_unknown: 1 }) }),
            account({
                account_key: 'vultr:acct',
                provider: 'vultr',
                currency: 'USD',
                totals: tot({ currency: 'USD', all_cents: 600, not_here_cents: 600, not_here_count: 1, not_here_unknown: 1 }),
            }),
        ];
        expect(totalsByCurrency(accounts, 'all')).toEqual([
            { currency: 'EUR', cents: 1018, atLeast: true },
            { currency: 'USD', cents: 600, atLeast: false },
        ]);
        expect(totalsByCurrency(accounts, 'not_here')).toEqual([
            { currency: 'EUR', cents: 459, atLeast: false },
            { currency: 'USD', cents: 600, atLeast: true },
        ]);
        expect(totalLine(t, { currency: 'EUR', cents: 1018, atLeast: true })).toBe('At least €10.18/month');
        expect(totalLine(t, { currency: 'USD', cents: 600, atLeast: false })).toBe('$6.00/month');
    });

    it('leaves out an account not read in full, read by an old helper, or with an error', () => {
        const t1 = tot({ all_cents: 500 });
        expect(totalsByCurrency([account({ complete: false, totals: t1 })], 'all')).toEqual([]);
        expect(totalsByCurrency([account({ servers_listed: false, totals: t1 })], 'all')).toEqual([]);
        expect(totalsByCurrency([account({ error_code: 'offline', totals: t1 })], 'all')).toEqual([]);
        expect(totalsByCurrency([account({ totals: t1 })], 'all')).toEqual([{ currency: 'EUR', cents: 500, atLeast: false }]);
        // Nothing known to add: no "€0.00".
        expect(totalsByCurrency([account()], 'all')).toEqual([]);
    });

    it('is a floor ("At least") when any account was left out', () => {
        const whole = account({ account_key: 'hetzner:acct', totals: tot({ all_cents: 918 }) });
        const offline = account({ account_key: 'hetzner:r9', error_code: 'offline', totals: tot({ all_cents: 700 }) });
        expect(totalsByCurrency([whole, offline], 'all')).toEqual([{ currency: 'EUR', cents: 918, atLeast: true }]);
        const partly = account({ account_key: 'hetzner:r9', complete: false });
        expect(totalsByCurrency([whole, partly], 'all')).toEqual([{ currency: 'EUR', cents: 918, atLeast: true }]);
        expect(totalLine(t, totalsByCurrency([whole, offline], 'all')[0])).toBe('At least €9.18/month');
    });

    it('a row price, or "Price unknown"', () => {
        expect(priceLine(t, 459, 'EUR')).toBe('€4.59/month');
        expect(priceLine(t, null, 'EUR')).toBe('Price unknown');
    });
});

describe('canDeleteRow', () => {
    const r = row({ can_delete: true });
    it('ANDs the shell verdict with the account flags', () => {
        expect(canDeleteRow(account(), r)).toBe(true);
        expect(canDeleteRow(account({ complete: false }), r)).toBe(false);
        expect(canDeleteRow(account({ servers_listed: false }), r)).toBe(false);
        expect(canDeleteRow(account({ busy: true }), r)).toBe(false);
        expect(canDeleteRow(account({ error_code: 'failed' }), r)).toBe(false);
        expect(canDeleteRow(account(), row({ can_delete: false }))).toBe(false);
    });
    it('never computes a Delete the shell did not give, whatever the place', () => {
        for (const place of ['here', 'here_setup', 'here_spare', 'this_setup', 'deleting', 'unknown'] as ServerPlace[]) {
            expect(canDeleteRow(account(), row({ place, can_delete: false })), place).toBe(false);
        }
    });
    it('a leftover only with its kind to hand the cleanup', () => {
        const l = { can_delete: true, item_kind: 'floating-ip' } as LeftoverRow;
        expect(canDeleteLeftover(account(), l)).toBe(true);
        expect(canDeleteLeftover(account(), { ...l, item_kind: '' })).toBe(false);
        expect(canDeleteLeftover(account({ busy: true }), l)).toBe(false);
        expect(canDeleteLeftover(account(), { ...l, can_delete: false })).toBe(false);
    });
});

describe('reminderText', () => {
    it('the count, then the money when every price is known', () => {
        expect(reminderText(t, { count: 2, totals: [{ currency: 'EUR', cents: 918 }], unknown: 0 })).toBe(
            '2 servers not on this phone · €9.18/month',
        );
        expect(reminderText(t, { count: 1, totals: [{ currency: 'EUR', cents: 459 }], unknown: 0 })).toBe(
            '1 server not on this phone · €4.59/month',
        );
        expect(
            reminderText(t, {
                count: 2,
                totals: [
                    { currency: 'EUR', cents: 459 },
                    { currency: 'USD', cents: 600 },
                ],
                unknown: 0,
            }),
        ).toBe('2 servers not on this phone · €4.59/month · $6.00/month');
    });
    it('the count only when a price is unknown', () => {
        expect(reminderText(t, { count: 3, totals: [{ currency: 'EUR', cents: 918 }], unknown: 1 })).toBe('3 servers not on this phone');
        expect(reminderText(t, { count: 3, totals: [], unknown: 0 })).toBe('3 servers not on this phone');
    });
    it('the desktop twin says "this computer"', () => {
        const dt = (k: string) => {
            const v = t(`${k}_desktop`);
            return v !== `${k}_desktop` ? v : t(k);
        };
        expect(reminderText(dt, { count: 2, totals: [], unknown: 0 })).toBe('2 servers not on this computer');
        expect(reminderText(dt, { count: 1, totals: [], unknown: 0 })).toBe('1 server not on this computer');
    });
});

describe('confirmLines', () => {
    it('per place, with what deleting stops', () => {
        expect(confirmLines(t, row({ place: 'daal_elsewhere', saves_cents: 459 }), 'EUR')).toEqual([
            'It may run a relay elsewhere. Its people lose the connection.',
            'Stops €4.59/month. This cannot be undone.',
        ]);
        expect(confirmLines(t, row({ place: 'spare', saves_cents: 459 }), 'EUR')[0]).toBe(t('pub.servers.warn.elsewhere'));
        expect(confirmLines(t, row({ place: 'not_daal', saves_cents: 600 }), 'USD')).toEqual([
            'Daal did not make it. Everything on it is erased.',
            'Stops $6.00/month. This cannot be undone.',
        ]);
    });
    it('without a known saving, only that it cannot be undone', () => {
        expect(confirmLines(t, row({ place: 'not_daal', saves_cents: null }), 'EUR')).toEqual([
            t('pub.servers.warn.not_daal'),
            'This cannot be undone.',
        ]);
    });
    it('the title names the server', () => {
        expect(confirmTitle(t, row({ name: 'web-1' }))).toBe(`Delete ${iso('web-1')}?`);
    });
});

describe('deleteResultKey and kinds', () => {
    it.each([
        ['deleted', 'pub.servers.result.deleted'],
        ['already_gone', 'pub.servers.result.gone'],
        ['kept_changed', 'pub.servers.result.changed'],
        ['E_STALE', 'pub.servers.result.changed'],
        ['kept_claimed', 'pub.servers.result.claimed'],
        ['E_ON_THIS_PHONE', 'pub.servers.result.claimed'],
        ['kept_protected', 'pub.servers.result.protected'],
        ['E_BUSY', 'pub.servers.result.busy'],
        ['E_SETUP_RUNNING', 'pub.servers.result.busy'],
        ['E_DEPLOY_TOO_OLD', 'pub.fail.deploy_too_old'],
        ['kept_list_unreadable', 'pub.servers.result.failed'],
        ['delete_failed', 'pub.servers.result.failed'],
        ['something new', 'pub.servers.result.failed'],
    ])('%s → %s', (code, key) => {
        expect(deleteResultKey(code)).toBe(key);
        expect(t(key)).not.toBe(key);
    });
    it('an address or a disk', () => {
        expect(t(leftoverKindKey('volume'))).toBe('Disk');
        expect(t(leftoverKindKey('block'))).toBe('Disk');
        expect(leftoverKindKey('primary-ip')).toBe('pub.account.kind.floating_ip');
        expect(leftoverKindKey('reserved-ip')).toBe('pub.account.kind.floating_ip');
    });
    it('names the hosting company', () => {
        expect(providerLabel(t, 'hetzner')).toBe('Hetzner');
        expect(providerLabel(t, 'acme')).toBe('Acme');
    });
});

describe('Persian', () => {
    // The Servers page shipped with English stand-ins (NEEDS-FABLE); its
    // Persian is now written and reviewed. Every key of the feature is real
    // Persian: not the English, Persian letters, the same placeholders.
    const keys = [
        ...Object.keys(sharedEn).filter((k) => k.startsWith('pub.servers.')),
        ...Object.keys(uiEn).filter((k) => k.startsWith('wiz.pick.')),
        'wiz.plan.existing.failed',
        'wiz.plan.existing.fresh.line',
        'pub.account.kind.volume',
        'pub.danger.rebuild.same.title',
        'pub.danger.rebuild.same.action',
        'pub.danger.rebuild.same.sub',
        'pub.relays.destroy.server_reused',
        'pub.fail.server_reused',
        'pub.fail.server_in_use',
        'pub.fail.server_in_use_desktop',
    ];
    const holes = (v: string) => [...v.matchAll(/\{[^}]+\}/g)].map((m) => m[0]).sort();
    it('every Servers key is written in Persian, placeholders kept', () => {
        expect(keys.length).toBeGreaterThanOrEqual(72);
        for (const k of [...PLACE_KEYS, ...keys]) {
            expect(fa(k), k).not.toBe(t(k));
            expect(fa(k), k).toMatch(/[\u0600-\u06FF]/);
            expect(holes(fa(k)), k).toEqual(holes(t(k)));
        }
    });
    it('a few lines read as reviewed', () => {
        expect(fa('pub.servers.title')).toBe('سرورها');
        expect(fa('wiz.pick.wipe')).toBe('هرچه رویش هست پاک می‌شود.');
        expect(fa('pub.servers.warn.not_daal').endsWith(fa('wiz.pick.wipe'))).toBe(true);
        expect(fa('pub.servers.delete.go')).toBe(fa('pub.relays.destroy.confirm.server_noaddr'));
        expect(fa('pub.servers.place.deleting')).toBe(fa('pub.account.deleting'));
    });
    it('nothing is waiting as an English stand-in', async () => {
        const { NEEDS_FABLE } = await import('../test/needsFable');
        expect([...NEEDS_FABLE]).toEqual([]);
    });
});
