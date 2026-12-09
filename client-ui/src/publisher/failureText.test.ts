// A failure is told in plain words; the raw error is kept, not shown as
// the sentence.
import { describe, expect, it } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import fa from '../i18n/d2/d2-extra.fa.json';
import { explainFailure, failureBlock, failureKey } from './failureText';

const EN = en as Record<string, string>;
const FA = fa as Record<string, string>;
const t = (k: string) => EN[k] ?? k;
// First-strong isolate around a value, as lib/format.ts `isolate` does.
const iso = (v: string) => `\u2068${v}\u2069`;

describe('failureKey', () => {
    it.each([
        ['context deadline exceeded', 'pub.fail.unreachable'],
        ['dial tcp 203.0.113.7:8443: connection refused', 'pub.fail.unreachable'],
        ['read: i/o timeout', 'pub.fail.unreachable'],
        ['E_HELPER_IP_STALE: allowlist', 'pub.helper_ip.stale'],
        ['E_RELAY_TOO_OLD: no rotate-tls verb', 'pub.rotate.too_old'],
        ['E_RELAY_KEYS_CHANGED: reality key', 'pub.relay_keys_changed'],
        ['E_CUSTODY_LOCKED: locked', 'pub.fail.locked'],
        ['some error nobody classified', 'pub.fail.generic'],
        ['', 'pub.fail.generic'],
    ])('%s → %s', (raw, key) => {
        expect(failureKey(raw)).toBe(key);
        expect(failureKey(new Error(raw))).toBe(key);
    });

    it('has a sentence for every explanation, in English and Persian', () => {
        for (const k of [
            'pub.fail.unreachable',
            'pub.fail.locked',
            'pub.fail.generic',
            'pub.helper_ip.stale',
            'pub.rotate.too_old',
            'pub.relay_keys_changed',
        ]) {
            expect(EN[k], `en ${k}`).toBeTruthy();
            expect(FA[k], `fa ${k}`).toBeTruthy();
        }
    });
});

describe('explainFailure', () => {
    it('never uses the raw error as the sentence', () => {
        const f = explainFailure(t, 'E_WHATEVER: context deadline exceeded (os error 110)');
        expect(f.message).toBe(EN['pub.fail.unreachable']);
        expect(f.message).not.toMatch(/E_|deadline|os error/);
        expect(f.detail).toBe('E_WHATEVER: context deadline exceeded (os error 110)');
    });

    it('survives a thrown value that is not a string or an Error', () => {
        expect(explainFailure(t, undefined)).toEqual({ message: EN['pub.fail.generic'], detail: '' });
        expect(explainFailure(t, { code: 7 }).message).toBe(EN['pub.fail.generic']);
    });

    it('as a block: plain words, a blank line, then the raw text', () => {
        expect(failureBlock(t, 'boom')).toBe(`${EN['pub.fail.generic']}\n\nboom`);
        expect(failureBlock(t, null)).toBe(EN['pub.fail.generic']);
    });
});

// A failed rotation (shapes.md §1d, lead decisions M1 and M2): what
// stands first, then the next step from the cause, with the raw text
// kept as the detail. The tails are the ones commands.rs writes
// (`address_move_undone`, `rotation_not_recorded`).
describe('a failed rotation', () => {
    const undone = (cause: string, reason = '-', detail = 'inner words') =>
        `E_ADDRESS_MOVE_UNDONE: ${cause} ${reason}: The address was not changed. ${detail}`;
    const lines = (raw: string) => explainFailure(t, raw).message.split('\n');

    it.each([
        ['mirrors_short', 'e_secret_missing', ['pub.rotate.next.e_secret_missing', 'pub.rotate.undone.then_again']],
        ['mirrors_short', 'e_custody_locked', ['pub.rotate.next.e_custody_locked', 'pub.rotate.undone.then_again']],
        ['mirrors_short', '-', ['pub.rotate.next.mirrors_short', 'pub.rotate.undone.then_again']],
        ['mirrors_skipped', 'no_pack_url', ['pub.fresh.skipped.no_pack_url', 'pub.rotate.undone.then_again']],
        ['mirrors_skipped', 'too_few_providers', ['pub.fresh.skipped.too_few_providers', 'pub.rotate.undone.then_again']],
        ['mirrors_blocked', 'pack_too_big', ['pub.addons.gittag.next.pack_too_big', 'pub.rotate.undone.then_again']],
        ['mirrors_blocked', 'helper_too_old', ['pub.addons.err.E_DEPLOY_TOO_OLD', 'pub.rotate.undone.then_again']],
        ['mirrors_blocked', 'no_pack_url', ['pub.fresh.skipped.no_pack_url', 'pub.rotate.undone.then_again']],
        // "Daal tries again" is never said of an undone move, and the
        // publish's own code (a locked key store) is only in Details:
        // "try again, or send Details" is true either way (T8).
        ['mirrors_blocked', 'sign_failed', ['pub.fail.generic']],
        ['over_budget', '-', ['pub.rotate.undone.over_budget']],
        // M2: the inner code's own sentence, after the line that the
        // address was not changed.
        ['E_CUSTODY_LOCKED', '-', ['pub.fail.locked']],
        ['E_SECRET_MISSING', '-', ['pub.fail.locked']],
        ['E_RELAY_UNREACHABLE', '-', ['pub.fail.unreachable']],
        ['E_DEPLOY_TOO_OLD', '-', ['pub.fail.deploy_too_old']],
        // The helper-address sentence names no step of its own (R12).
        ['E_HELPER_IP_STALE', '-', ['pub.helper_ip.stale', 'pub.rotate.undone.retry']],
        ['E_HELPER_IP_MISSING', '-', ['pub.helper_ip.stale', 'pub.rotate.undone.retry']],
        // Not coded: no extra line.
        ['error', '-', []],
        // Words this build does not know: the generic sentence, as
        // before the code existed.
        ['E_SOMETHING_NEW', '-', ['pub.fail.generic']],
        ['mirrors_short', 'a_new_word', ['pub.rotate.next.mirrors_short', 'pub.rotate.undone.then_again']],
        ['mirrors_skipped', 'a_new_word', ['pub.fail.generic']],
        ['mirrors_blocked', 'signed_pack_changed', ['pub.fail.generic']],
        ['a_new_cause', '-', ['pub.fail.generic']],
    ])('undone, %s %s', (cause, reason, next) => {
        const raw = undone(cause, reason);
        expect(failureKey(raw)).toBe('pub.rotate.undone');
        // Every undone message ends with the control-panel check: the
        // give-back of the new address may have failed (T1, R4).
        expect(lines(raw)).toEqual(['pub.rotate.undone', ...next, 'pub.rotate.undone.check'].map((k) => EN[k]));
        expect(explainFailure(t, raw).detail).toBe(raw);
        expect(failureBlock(t, raw)).toBe(`${explainFailure(t, raw).message}\n\n${raw}`);
    });

    it('undone with a tail it cannot read: what stands, then the generic sentence', () => {
        expect(lines('E_ADDRESS_MOVE_UNDONE: garbled')).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.fail.generic'],
            EN['pub.rotate.undone.check'],
        ]);
    });

    it('never says the move was undone or tells to retry without the control-panel check (T1, R4)', () => {
        // The give-back of the new address can fail on every cause; the
        // wizard sends the same words then.
        expect(EN['pub.rotate.undone.over_budget']).not.toMatch(/undid/);
        expect(EN['pub.rotate.undone.check']).toMatch(/control panel/);
        expect(EN['pub.rotate.undone.check']).toMatch(/release it there first/);
    });

    it('the same inner code arriving alone still says only its own sentence', () => {
        expect(explainFailure(t, 'E_CUSTODY_LOCKED: locked').message).toBe(EN['pub.fail.locked']);
    });

    const notRecorded = (level: string, fip: string, ip: string) =>
        `E_ROTATION_NOT_RECORDED: ${level} ${fip} ${ip}: The address move stands and was not undone. Cause: db: not found`;

    it('not recorded, an L3 off a floating IP: still reserved and billing, with the address and id', () => {
        const raw = notRecorded('L3', 'fip-old', '203.0.113.5');
        expect(lines(raw)).toEqual([
            EN['pub.rotate.not_recorded.l3'],
            EN['pub.rotate.not_recorded.people'],
            EN['pub.rotate.not_recorded.prior_fip'].replace('{address}', iso('203.0.113.5')).replace('{id}', iso('fip-old')),
        ]);
        // Release comes after a new file for each person (T2, R1): the
        // previous address is how people who were not told still connect.
        expect(EN['pub.rotate.not_recorded.prior_fip']).toMatch(/still connect through it/);
        expect(EN['pub.rotate.not_recorded.prior_fip'].indexOf('new file')).toBeLessThan(
            EN['pub.rotate.not_recorded.prior_fip'].indexOf('Then release it'),
        );
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.l3');
        expect(explainFailure(t, raw).detail).toBe(raw);
    });

    it('not recorded, an L3 off the server’s own address: it still answers', () => {
        const raw = notRecorded('L3', '-', '2001:db8::5');
        expect(lines(raw)).toEqual([
            EN['pub.rotate.not_recorded.l3'],
            EN['pub.rotate.not_recorded.people'],
            EN['pub.rotate.not_recorded.prior_own'].replace('{address}', iso('2001:db8::5')),
        ]);
    });

    it('not recorded, an L3 with no previous address known: no line about it', () => {
        expect(lines(notRecorded('L3', '-', '-'))).toEqual([EN['pub.rotate.not_recorded.l3'], EN['pub.rotate.not_recorded.people']]);
    });

    it.each(['L4', 'L5', 'L6', 'L1', 'L2'])('not recorded, %s (a new server): every file must be renewed', (level) => {
        const raw = notRecorded(level, '-', '-');
        expect(lines(raw)).toEqual([EN['pub.rotate.not_recorded.other'], EN['pub.renew.after_rebuild']]);
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.other');
    });

    it.each(['L7', 'L8'])('not recorded, %s: the relay was changed, nothing about an address', (level) => {
        const raw = notRecorded(level, '-', '-');
        expect(lines(raw)).toEqual([EN['pub.rotate.not_recorded.other'], EN['pub.rotate.not_recorded.people']]);
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.other');
    });

    it('an id keeps its own order inside a Persian line (R7)', () => {
        const id = '12345678-abcd-4ef0-9abc-0123456789ab';
        const raw = notRecorded('L3', id, '203.0.113.5');
        const msg = explainFailure((k) => FA[k] ?? k, raw).message;
        expect(msg).toContain(iso(id));
    });

    it('not recorded, a tail it cannot read: what stands, generically', () => {
        expect(lines('E_ROTATION_NOT_RECORDED: ???')).toEqual([EN['pub.rotate.not_recorded.other'], EN['pub.rotate.not_recorded.people']]);
    });

    it('a refresh address that may hold the update is never "not told" (review G-8)', () => {
        const five = (mirrors: string) =>
            `E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - ${mirrors}: The address move stands and was not undone. Cause: db: not found`;
        expect(lines(five('mirrors_unconfirmed'))[1]).toBe(EN['pub.rotate.not_recorded.people']);
        expect(lines(five('mirrors_none'))[1]).toBe(EN['pub.rotate.not_recorded.not_told']);
    });

    it('never promises that people were told', () => {
        expect(EN['pub.rotate.not_recorded.people']).toMatch(/cannot tell whether/);
    });

    it('an older wizard that sends neither code: as before', () => {
        const old = 'pricing: the address swap took 31s, over the 15s budget';
        expect(explainFailure(t, old)).toEqual({ message: EN['pub.fail.generic'], detail: old });
        expect(explainFailure(t, 'E_CUSTODY_LOCKED: locked')).toEqual({ message: EN['pub.fail.locked'], detail: 'E_CUSTODY_LOCKED: locked' });
        expect(explainFailure(t, 'dial tcp: i/o timeout').message).toBe(EN['pub.fail.unreachable']);
    });

    it('every line has English, with no em dash; and Persian once the Persian lane has run', () => {
        const keys = [
            'pub.rotate.undone',
            'pub.rotate.undone.over_budget',
            'pub.rotate.undone.retry',
            'pub.rotate.undone.then_again',
            'pub.rotate.undone.check',
            'pub.rotate.not_recorded.l3',
            'pub.rotate.not_recorded.other',
            'pub.rotate.not_recorded.people',
            'pub.rotate.not_recorded.prior_fip',
            'pub.rotate.not_recorded.prior_own',
        ];
        for (const k of keys) {
            expect(EN[k], `en ${k}`).toBeTruthy();
            expect(EN[k]).not.toContain('—');
            expect(FA[k], `fa ${k}`).toBeTruthy();
        }
    });
});

// Design-2G: the tails of this build. The undone move names the new
// address it could not give back; the not-recorded one says what went
// out. Tails from an older app keep their lines (above).
describe('a failed rotation, this build’s tails', () => {
    const lines = (raw: string) => explainFailure(t, raw).message.split('\n');
    const undone3 = (cause: string, reason: string, leaked: string, detail = 'inner words') =>
        `E_ADDRESS_MOVE_UNDONE: ${cause} ${reason} ${leaked}: The address was not changed. ${detail}`;

    it('an undone move whose new address leaked ends with its id, not the general check', () => {
        expect(lines(undone3('over_budget', '-', 'fip-9902'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.rotate.undone.over_budget'],
            EN['pub.rotate.undone.leaked'].replace('{id}', iso('fip-9902')),
        ]);
    });

    it('an undone move that gave its new address back has no closing line', () => {
        expect(lines(undone3('over_budget', '-', '-'))).toEqual([EN['pub.rotate.undone'], EN['pub.rotate.undone.over_budget']]);
    });

    it('two words (an older app) still end with the check', () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: over_budget -: The address was not changed. x';
        expect(lines(raw).at(-1)).toBe(EN['pub.rotate.undone.check']);
    });

    it('two words followed by an inner code are not read as an id', () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: error -: E_CUSTODY_LOCKED: the key store is locked';
        expect(lines(raw).at(-1)).toBe(EN['pub.rotate.undone.check']);
    });

    it('a publish blocked by the key store says the lock sentence (BLOCKED-REASON-WORD)', () => {
        expect(lines(undone3('mirrors_blocked', 'e_custody_locked', '-'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.fail.locked'],
        ]);
        expect(lines(undone3('mirrors_blocked', 'e_secret_missing', '-'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.fail.locked'],
        ]);
    });

    const nr5 = (fip: string, ip: string, note: string, mirrors: string) =>
        `E_ROTATION_NOT_RECORDED: L3 ${fip} ${ip} ${note} ${mirrors}: The address move stands. Cause: db: not found`;
    const prior = EN['pub.rotate.not_recorded.prior_kept']
        .replace('{address}', iso('203.0.113.5'))
        .replace('{id}', iso('fip-old'));

    it.each([
        ['not_tried', 'not_tried', ['pub.rotate.not_recorded.unfinished']],
        ['written', '-', ['pub.rotate.not_recorded.l3', 'pub.rotate.not_recorded.told']],
        ['-', 'mirrors_ok', ['pub.rotate.not_recorded.l3', 'pub.rotate.not_recorded.told']],
        ['unconfirmed', '-', ['pub.rotate.not_recorded.l3', 'pub.rotate.not_recorded.people']],
        ['not_written', '-', ['pub.rotate.not_recorded.l3', 'pub.rotate.not_recorded.not_told']],
        ['-', 'mirrors_short', ['pub.rotate.not_recorded.l3', 'pub.rotate.warn.mirrors_short']],
        ['-', '-', ['pub.rotate.not_recorded.l3', 'pub.rotate.not_recorded.not_told']],
    ])('not recorded, note %s mirrors %s', (note, mirrors, keys) => {
        expect(lines(nr5('fip-old', '203.0.113.5', note, mirrors))).toEqual([...keys.map((k) => EN[k]), prior]);
    });

    it('not recorded, five words with an IPv6 own address', () => {
        expect(lines(nr5('-', '2001:db8::5', 'written', '-'))).toEqual([
            EN['pub.rotate.not_recorded.l3'],
            EN['pub.rotate.not_recorded.told'],
            EN['pub.rotate.not_recorded.prior_own'].replace('{address}', iso('2001:db8::5')),
        ]);
    });

    it('not recorded, a rebuild rung with five words: every file must be renewed', () => {
        const raw = 'E_ROTATION_NOT_RECORDED: L4 - - - mirrors_ok: The relay was changed. Cause: x';
        expect(lines(raw)).toEqual([EN['pub.rotate.not_recorded.other'], EN['pub.renew.after_rebuild']]);
    });

    it.each([
        ['E_ADDRESS_IS_KEPT: that address is kept', 'pub.danger.address.field.fip_kept'],
        ['E_RELAY_ADDRESSES_FULL: 4 addresses', 'pub.rotate.addresses_full'],
        ['E_ADDRESS_STILL_NEEDED: not confirmed out', 'pub.relays.kept.still_needed'],
    ])('%s has its own sentence', (raw, key) => {
        expect(failureKey(raw)).toBe(key);
        expect(EN[key]).toBeTruthy();
    });
});
