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
import srcFa from '../../../client-shared/i18n/d2-extra.fa.json';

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
const { KeptAddresses, keptLineKey, keptWaitKey } = await import('./DestroyAddresses');
const { releaseResultKey } = await import('./destroyReport');
const { standbyNotTold, priorMirrorsOf } = await import('./addons/AddonsSection');
const { noteWrittenBy } = await import('./FreshnessPanel');
const { keyStoreNextKey, mirrorNextKey } = await import('./rotationWarnings');
const en = (k: string) => translate('en', k);
const EN = srcEn as Record<string, string>;
const FA = srcFa as Record<string, string>;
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
    it.each(['pack', 'github', 'refresh', 'code', 'none'])('not safe, waiting on %s: its wait line and only the "anyway" button', async (wait) => {
        await mountCard([entry({ wait_on: wait })], []);
        expect(tid('kept-addresses')).toBeTruthy();
        expect(tid('kept-state')?.textContent).toBe(en(`pub.relays.kept.wait.${wait}`));
        expect(btn('kept-give-back-anyway')).toBeTruthy();
        expect(btn('kept-give-back')).toBeNull();
    });

    it('not safe, waiting on GitHub: the wait line stays beside "Give it back anyway" (lead ruling C, OE2-07 reversed)', async () => {
        await mountCard([entry({ wait_on: 'github' })], []);
        expect(tid('kept-state')?.textContent).toBe(en('pub.relays.kept.wait.github'));
        expect(body().textContent).toContain(en('pub.relays.kept.old').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(btn('kept-give-back-anyway')?.textContent).toBe(en('pub.relays.kept.give_back_anyway'));
        // With no button (a relay that is not working) the line stays.
        await rig.unmountAll();
        await mountCard([entry({ wait_on: 'github' })], [], false);
        expect(tid('kept-state')?.textContent).toBe(en('pub.relays.kept.wait.github'));
    });

    it('waiting on the file at the download address: its own line, never the "new file for each person" line (packseen)', async () => {
        const { keptWaitKey } = await import('./DestroyAddresses');
        expect(keptWaitKey('pack')).toBe('pub.relays.kept.wait.pack');
        expect(keptWaitKey('github')).toBe('pub.relays.kept.wait.github');
        expect(keptWaitKey('refresh')).toBe('pub.relays.kept.wait.refresh');
        expect(keptWaitKey('none')).toBe('pub.relays.kept.wait.none');
        // Wave 10 E5: the file for everyone is the one reason left.
        expect(keptWaitKey('everyone')).toBe('pub.relays.kept.wait.everyone');
        // 'made': every file names the address in use (review repair-E5); not the 'new files' line.
        expect(keptWaitKey('made')).toBe('pub.relays.kept.still_needed');
        expect(EN['pub.relays.kept.wait.everyone']).toBe('Replace the file for everyone first.');
        expect(keptWaitKey('a_newer_word')).toBe('pub.relays.kept.wait.none');
        expect(EN['pub.relays.kept.wait.pack']).not.toBe(EN['pub.relays.kept.wait.none']);
        expect(EN['pub.relays.kept.wait.pack'].split(/\s+/).length).toBeLessThanOrEqual(12);
    });

    it('KEPT-STATE-LINE: a safe first address does not hide the wait line of a later one', async () => {
        const { all } = await import('../test/miniDom');
        await mountCard(
            [
                entry({ ip: '198.51.100.41', fip_id: 'a', safe_to_release: true, wait_on: 'none' }),
                entry({ ip: '198.51.100.42', fip_id: 'b', wait_on: 'github' }),
                entry({ ip: '198.51.100.43', fip_id: 'c', wait_on: 'github' }),
                entry({ ip: '198.51.100.44', fip_id: 'd', wait_on: 'refresh' }),
            ],
            [],
        );
        const lines = all(body(), (n) => n.getAttribute?.('data-testid') === 'kept-state').map((n) => n.textContent);
        // Once per run of the same wait, under the first unsafe one.
        expect(lines).toEqual([en('pub.relays.kept.wait.github'), en('pub.relays.kept.wait.refresh')]);
    });

    it('KEPT-CODE: the address a standby switch left names the code, still behind the "anyway" sheet', async () => {
        expect(keptWaitKey('code')).toBe('pub.relays.kept.wait.code');
        expect(keptWaitKey('none')).toBe('pub.relays.kept.wait.none');
        expect(keptWaitKey('some_new_word')).toBe('pub.relays.kept.wait.none');
        const calls: [string, boolean][] = [];
        await mountCard([entry({ kept: 'standby_switch', wait_on: 'code' })], calls);
        expect(tid('kept-state')?.textContent).toBe(EN['pub.relays.kept.wait.code']);
        expect(btn('kept-give-back')).toBeNull();
        await rig.click(btn('kept-give-back-anyway'));
        expect(calls).toEqual([]);
        expect(body().textContent).toContain(en('pub.relays.kept.anyway.title'));
        await rig.click(btn('confirm-cancel'));
        expect(calls).toEqual([]);
    });

    it('wave 11 E3: nobody on the list, the file for everyone on the new address: its own true line, still behind "anyway"', async () => {
        expect(keptWaitKey('everyone_made')).toBe('pub.relays.kept.wait.everyone_made');
        // People exist: they may not have opened their files yet.
        expect(keptWaitKey('made')).toBe('pub.relays.kept.still_needed');
        expect(EN['pub.relays.kept.wait.everyone_made']).toBe('The file for everyone has the new address.');
        expect(FA['pub.relays.kept.wait.everyone_made']).toBeTruthy();
        expect(FA['pub.relays.kept.wait.everyone_made']).not.toBe(EN['pub.relays.kept.wait.everyone_made']);
        const calls: [string, boolean][] = [];
        await mountCard([entry({ kept: 'standby_switch', wait_on: 'everyone_made' })], calls);
        expect(tid('kept-state')?.textContent).toBe(EN['pub.relays.kept.wait.everyone_made']);
        expect(body().textContent).not.toContain(EN['pub.relays.kept.still_needed']);
        expect(btn('kept-give-back')).toBeNull();
        await rig.click(btn('kept-give-back-anyway'));
        expect(calls).toEqual([]);
        expect(body().textContent).toContain(en('pub.relays.kept.anyway.title'));
    });

    it('KEPT-CODE: two entries on the code say it once', async () => {
        const { all } = await import('../test/miniDom');
        await mountCard(
            [
                entry({ ip: '198.51.100.41', fip_id: 'a', kept: 'standby_switch', wait_on: 'code' }),
                entry({ ip: '198.51.100.42', fip_id: 'b', kept: 'standby_switch', wait_on: 'code' }),
            ],
            [],
        );
        const lines = all(body(), (n) => n.getAttribute?.('data-testid') === 'kept-state').map((n) => n.textContent);
        expect(lines).toEqual([en('pub.relays.kept.wait.code')]);
    });

    it('KEPT-CODE: both catalogs carry the line, the Persian is not the English stand-in', () => {
        expect(EN['pub.relays.kept.wait.code']).toBeTruthy();
        expect(FA['pub.relays.kept.wait.code']).toBeTruthy();
        expect(FA['pub.relays.kept.wait.code']).not.toBe(EN['pub.relays.kept.wait.code']);
    });

    it('safe: no state line (the button says it), and the plain button gives it back at once', async () => {
        const calls: [string, boolean][] = [];
        await mountCard([entry({ safe_to_release: true, wait_on: 'none' })], calls);
        expect(tid('kept-state')).toBeNull();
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
        await mountCard([entry({ failed: true, wait_on: 'none' })], []);
        expect(body().textContent).toContain(en('pub.relays.kept.failed_line').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(tid('kept-state')?.textContent).toBe(en('pub.relays.kept.wait.none'));
        expect(btn('kept-give-back-anyway')).toBeTruthy();
        expect(btn('kept-give-back')).toBeNull();
    });

    it('no Details fold on the kept rows: the wait line and the confirm say it (CALM-TEXT)', async () => {
        await mountCard([entry({ kept: 'leaked_new', safe_to_release: true, wait_on: 'none' })], []);
        expect(btn('kept-details')).toBeNull();
        await rig.unmountAll();
        await mountCard([entry()], []);
        expect(btn('kept-details')).toBeNull();
        // The cut-off is said by the confirm of "Give it back anyway".
        expect(en('pub.relays.kept.anyway.body')).toMatch(/cut off/);
    });

    it('KEPT-ID-CHECK: a pair the hosting company does not match has its own line and no button, so no endless retry', async () => {
        await mountCard([entry({ mismatch: true, wait_on: 'none' })], []);
        expect(body().textContent).toContain(en('pub.relays.kept.mismatch_line').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(btn('kept-give-back-anyway')).toBeNull();
        expect(btn('kept-give-back')).toBeNull();
        expect(tid('kept-state')).toBeNull();
        expect(releaseResultKey('address_mismatch')).toBe('pub.relays.kept.result.address_mismatch');
        expect(keptLineKey('not_told', true, true)).toBe('pub.relays.kept.mismatch_line');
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
            'pub.relays.kept.wait.pack',
            'pub.relays.kept.wait.github',
            'pub.relays.kept.wait.refresh',
            'pub.relays.kept.wait.code',
            'pub.relays.kept.wait.none',
            'pub.relays.kept.result.detached_only',
            'pub.relays.kept.mismatch_line',
            'pub.relays.kept.result.address_mismatch',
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
            // The unfinished move names its step, "Close and change it
            // again." (CALM-TEXT danger-address design 2 §2.3): 13 words,
            // inside the 14-word line of tools/check-screen-text.mjs.
            expect(EN[k].split(/\s+/).length, k).toBeLessThanOrEqual(k === 'pub.rotate.not_recorded.unfinished' ? 13 : 12);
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
