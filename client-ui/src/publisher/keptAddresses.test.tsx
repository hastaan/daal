// Design-2G: old addresses an address move kept (S1), the standby code
// sheet reading the refresh-address fact from the answer (S3), and the
// publish result reading note_outcome (S3, PUB-4).
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { KeptAddressSummary, PublishReport } from './wizardCommands';
import srcEn from '../../../client-shared/i18n/d2-extra.en.json';

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string) => {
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
const { KeptAddresses, keptLineKey } = await import('./DestroyAddresses');
const { releaseResultKey } = await import('./destroyReport');
const { standbyNotTold, priorMirrorsOf } = await import('./addons/AddonsSection');
const { noteWrittenBy } = await import('./FreshnessPanel');
const { keyStoreNextKey, mirrorNextKey } = await import('./rotationWarnings');
const en = (k: string) => translate('en', k);
const EN = srcEn as Record<string, string>;
const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const btn = (id: string) => byAttr(body(), 'data-button', id);

function entry(over: Partial<KeptAddressSummary> = {}): KeptAddressSummary {
    return { ip: '198.51.100.40', fip_id: 'fip-old', kept: 'not_told', at_unix: 1, safe_to_release: false, wait_on: 'github', ...over };
}

async function mountCard(kept: KeptAddressSummary[], calls: [string, boolean][], canAct = true) {
    return rig.mount(
        <KeptAddresses t={en} kept={kept} canAct={canAct} busy="" onGiveBack={(ip, anyway) => calls.push([ip, anyway])} />,
    );
}

describe('the relay card lists kept addresses (S1)', () => {
    it.each(['github', 'refresh', 'none'])('not safe, waiting on %s: its wait line and only the "anyway" button', async (wait) => {
        await mountCard([entry({ wait_on: wait })], []);
        expect(tid('kept-addresses')).toBeTruthy();
        expect(tid('kept-state')?.textContent).toBe(en(`pub.relays.kept.wait.${wait}`));
        expect(btn('kept-give-back-anyway')).toBeTruthy();
        expect(btn('kept-give-back')).toBeNull();
    });

    it('safe: the safe line and the plain button, which gives it back at once', async () => {
        const calls: [string, boolean][] = [];
        await mountCard([entry({ safe_to_release: true, wait_on: 'none' })], calls);
        expect(tid('kept-state')?.textContent).toBe(en('pub.relays.kept.safe'));
        expect(btn('kept-give-back-anyway')).toBeNull();
        await rig.click(btn('kept-give-back'));
        expect(calls).toEqual([['198.51.100.40', false]]);
    });

    it('a spare address from an undone move: the spare line and the plain button, no wait line', async () => {
        await mountCard([entry({ kept: 'leaked_new', safe_to_release: true, wait_on: 'none' })], []);
        expect(body().textContent).toContain(en('pub.relays.kept.spare').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(tid('kept-state')).toBeNull();
        expect(btn('kept-give-back')).toBeTruthy();
    });

    it('"anyway" calls nothing until the sheet is confirmed, then calls with anyway', async () => {
        const calls: [string, boolean][] = [];
        await mountCard([entry()], calls);
        await rig.click(btn('kept-give-back-anyway'));
        expect(calls).toEqual([]);
        expect(body().textContent).toContain(en('pub.relays.kept.anyway.title'));
        await rig.click(btn('confirm-cancel'));
        expect(calls).toEqual([]);
        await rig.click(btn('kept-give-back-anyway'));
        await rig.click(btn('confirm-yes'));
        expect(calls).toEqual([['198.51.100.40', true]]);
    });

    it('a failed give-back of an old address keeps its wait line and the sheet (G-10)', async () => {
        await mountCard([entry({ failed: true })], []);
        expect(body().textContent).toContain(en('pub.relays.kept.failed_line').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(tid('kept-state')?.textContent).toBe(en('pub.relays.kept.wait.github'));
        expect(btn('kept-give-back-anyway')).toBeTruthy();
        expect(btn('kept-give-back')).toBeNull();
    });

    it('Details about why an old address was kept show only when one is listed (G-9)', async () => {
        await mountCard([entry({ kept: 'leaked_new', safe_to_release: true, wait_on: 'none' })], []);
        expect(btn('kept-details')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.relays.kept.details'));
        await rig.unmountAll();
        await mountCard([entry()], []);
        expect(btn('kept-details')).toBeTruthy();
    });

    it('no buttons on a relay that is not working; the lines stay', async () => {
        await mountCard([entry()], [], false);
        expect(btn('kept-give-back-anyway')).toBeNull();
        expect(btn('kept-give-back')).toBeNull();
        expect(body().textContent).toContain(en('pub.relays.kept.old').replace('{ip}', '⁨198.51.100.40⁩'));
    });

    it('an older app (no kept list) shows nothing', async () => {
        await mountCard([], []);
        expect(tid('kept-addresses')).toBeNull();
    });

    it('each kind has its line, a word from a newer app reads as an old address', () => {
        expect(keptLineKey('release_failed')).toBe('pub.relays.kept.failed_line');
        expect(keptLineKey('standby_switch')).toBe('pub.relays.kept.old');
        expect(keptLineKey('some_new_word')).toBe('pub.relays.kept.old');
        expect(releaseResultKey('detached_only')).toBe('pub.relays.kept.result.detached_only');
    });

    it('every main line stays within the screen-text limit', () => {
        for (const k of [
            'pub.relays.kept.old',
            'pub.relays.kept.spare',
            'pub.relays.kept.failed_line',
            'pub.relays.kept.safe',
            'pub.relays.kept.wait.github',
            'pub.relays.kept.wait.refresh',
            'pub.relays.kept.wait.none',
            'pub.relays.kept.result.detached_only',
            'pub.relays.kept.still_needed',
            'pub.rotate.addresses_full',
            'pub.rotate.undone.leaked',
            'pub.rotate.not_recorded.told',
            'pub.rotate.not_recorded.not_told',
            'pub.rotate.not_recorded.unfinished',
            'pub.rotate.not_recorded.prior_kept',
            'pub.danger.address.field.fip_kept',
        ]) {
            expect(EN[k], k).toBeTruthy();
            expect(EN[k].split(/\s+/).length, k).toBeLessThanOrEqual(12);
        }
        // A confirm sheet: two short lines.
        expect(EN['pub.relays.kept.anyway.body'].split('\n').length).toBe(2);
    });
});

describe('the standby code sheet (S3)', () => {
    it('reads the refresh-address fact from the answer', () => {
        expect(priorMirrorsOf({ prior_pack_had_refresh_addresses: true })).toBe(1);
        expect(priorMirrorsOf({ prior_pack_had_refresh_addresses: false })).toBe(0);
        expect(priorMirrorsOf({})).toBeNull();
    });

    it('not_written with no refresh addresses is "not told" now that the second write is folded in', () => {
        const r = { refresh_note_published: true, note_outcome: 'not_written', prior_pack_had_refresh_addresses: false };
        expect(standbyNotTold(r, priorMirrorsOf(r))).toBe('no');
        expect(standbyNotTold({ ...r, note_outcome: 'unconfirmed' }, 0)).toBe('maybe');
        expect(standbyNotTold({ ...r, note_outcome: 'written' }, 0)).toBeNull();
    });

    it('an older app without the fact: not_written is "could not confirm"', () => {
        const r: { refresh_note_published: boolean; note_outcome: string; prior_pack_had_refresh_addresses?: boolean } = {
            refresh_note_published: true,
            note_outcome: 'not_written',
        };
        expect(standbyNotTold(r, priorMirrorsOf(r))).toBe('maybe');
    });
});

describe('the publish result reads note_outcome (S3)', () => {
    const report = (over: Partial<PublishReport> = {}): PublishReport => ({
        results: [],
        succeeded: 0,
        min_mirrors: 0,
        sequence: 1,
        not_after: '',
        blocked_reason: '',
        ...over,
    });

    it('from the report when it says', async () => {
        expect(await noteWrittenBy(report({ note_outcome: 'written' }), 1, 0)).toBe(true);
        expect(await noteWrittenBy(report({ note_outcome: 'unconfirmed' }), 1, 0)).toBe(false);
    });

    it('an older app: the row read after it stands in (here it cannot be read)', async () => {
        expect(await noteWrittenBy(report(), 1, 0)).toBeNull();
        expect(await noteWrittenBy(report({ note_outcome: '' }), 1, 0)).toBeNull();
    });
});

describe('a publish blocked by the key store (BLOCKED-REASON-WORD)', () => {
    it.each([
        ['e_custody_locked', 'pub.rotate.next.e_custody_locked'],
        ['e_custody_backend', 'pub.rotate.next.e_custody_locked'],
        ['e_custody_wrong_pass', 'pub.rotate.next.e_custody_locked'],
        ['e_legacy_pin_required', 'pub.rotate.next.e_custody_locked'],
        ['e_secret_missing', 'pub.fail.locked'],
    ])('%s → %s', (word, key) => {
        expect(keyStoreNextKey(word)).toBe(key);
        expect(mirrorNextKey('mirrors_blocked', word)).toBe(key);
    });

    it('a word that is not a key store word names nothing new', () => {
        expect(keyStoreNextKey('sign_failed')).toBeUndefined();
    });
});
