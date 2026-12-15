// A failure is told in plain words; the raw error is kept, not shown as
// the sentence.
import { describe, expect, it } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import fa from '../i18n/d2/d2-extra.fa.json';
import { explainFailure, failureBlock, failureKey, failureParts, nothingSent, rotationFailureKeys } from './failureText';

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
        // Not a lock: the key is not on this phone (X-11).
        ['E_SECRET_MISSING: no hetzner token', 'pub.fail.key_missing'],
        ['E_NOT_SUPPORTED: x', 'pub.fail.not_supported'],
        // R33: a relay still starting is not this network's address,
        // even though its tail names a refused connect.
        ['E_RELAY_STARTING: the relay answers people but its management port refused the call: dial tcp 203.0.113.7:17847: connect: connection refused', 'pub.fail.relay_starting'],
        // Wave 12: a mistyped Daal address says so, under the field's words;
        // the old uncoded wrap stays generic.
        ['E_DAAL_ADDRESS_INVALID: recipient address: daal address: invalid length', 'pub.recipients.add.bad_address'],
        ['pricing: recipient address: daal address: invalid length', 'pub.fail.generic'],
        // Wave 12: a health check a relay change ran through is no verdict.
        ['E_RELAY_CHANGING: a change to this relay ran during the check; nothing was concluded', 'pub.health.changing'],
        // Server visibility (spec §8): each refused before anything ran.
        ['E_SERVER_IN_USE_HERE: 4 relay 4 on this phone runs on server 58; nothing was run', 'pub.fail.server_in_use'],
        ['E_ON_THIS_PHONE: server 58 is used here', 'pub.servers.result.claimed'],
        ['E_HAS_EXTRAS: relay 4 holds more than its server; nothing was run', 'wiz.pick.fresh.extras'],
        ['E_STALE: relay 4 does not run on server 58 as it did', 'pub.servers.result.changed'],
        ['E_BUSY: a relay is changing now; nothing was run', 'pub.servers.result.busy'],
        ['E_UNSUPPORTED: digitalocean', 'pub.servers.result.failed'],
        ['E_SERVER_REUSED: 58123401 now runs another relay', 'pub.fail.server_reused'],
        // E_SERVER_EXISTS is its own code, not a prefix of these.
        ['E_SERVER_EXISTS: 58 daal-relay-4', 'pub.fail.server_exists'],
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
            'pub.fail.key_missing',
            'pub.fail.generic',
            'pub.helper_ip.stale',
            'pub.rotate.too_old',
            'pub.relay_keys_changed',
            'pub.recipients.add.bad_address',
            'pub.health.changing',
            'pub.fail.server_in_use',
            'pub.fail.server_in_use_desktop',
            'pub.fail.server_reused',
            'pub.servers.result.claimed',
            'pub.servers.result.changed',
            'pub.servers.result.busy',
            'pub.servers.result.failed',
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
    // Every line's key, in order, with the ones under "Details" marked
    // (CALM-TEXT): the sheet's own button is the retry, so no line says it.
    const keys = (raw: string) => rotationFailureKeys(raw).map((l) => (l.fold ? `${l.key} (fold)` : l.key));

    it.each([
        ['mirrors_short', 'e_secret_missing', ['pub.rotate.next.e_secret_missing']],
        ['mirrors_short', 'e_custody_locked', ['pub.rotate.next.e_custody_locked']],
        ['mirrors_short', '-', ['pub.rotate.next.mirrors_short']],
        ['mirrors_skipped', 'no_pack_url', ['pub.fresh.skipped.no_pack_url']],
        ['mirrors_skipped', 'too_few_providers', ['pub.fresh.skipped.too_few_providers']],
        ['mirrors_blocked', 'pack_too_big', ['pub.addons.gittag.next.pack_too_big']],
        ['mirrors_blocked', 'helper_too_old', ['pub.addons.err.E_DEPLOY_TOO_OLD']],
        ['mirrors_blocked', 'no_pack_url', ['pub.fresh.skipped.no_pack_url']],
        // "Daal tries again" is never said of an undone move, and the
        // publish's own code (a locked key store) is only in Details:
        // "try again, or send Details" is true either way (T8).
        ['mirrors_blocked', 'sign_failed', ['pub.fail.generic']],
        ['over_budget', '-', ['pub.rotate.undone.over_budget (fold)']],
        // M2: the inner code's own sentence, under Details (OW-11): in
        // view only that nothing changed and the money line. A cause no
        // retry can fix stays in view (CALM-TEXT danger-address design 2
        // §2.2): "Update Daal to do this.", a locked Daal as its step only
        // (L5), a server that shows a different key (L9, why under Details).
        // A missing key has its own sentence, in view (no retry brings it back).
        ['E_CUSTODY_LOCKED', '-', ['pub.rotate.next.e_custody_locked']],
        ['E_SECRET_MISSING', '-', ['pub.fail.key_missing']],
        ['E_RELAY_KEYS_CHANGED', '-', ['pub.relay_keys_changed', 'pub.relay_keys_changed.more (fold)']],
        ['E_RELAY_UNREACHABLE', '-', ['pub.fail.unreachable (fold)']],
        ['E_DEPLOY_TOO_OLD', '-', ['pub.fail.deploy_too_old']],
        // The helper-address sentence; the button is the retry.
        ['E_HELPER_IP_STALE', '-', ['pub.helper_ip.stale (fold)']],
        ['E_HELPER_IP_MISSING', '-', ['pub.helper_ip.stale (fold)']],
        // Not coded: no extra line.
        ['error', '-', []],
        // Words this build does not know: the generic sentence, as
        // before the code existed (under Details, like any inner code).
        ['E_SOMETHING_NEW', '-', ['pub.fail.generic (fold)']],
        ['mirrors_short', 'a_new_word', ['pub.rotate.next.mirrors_short']],
        ['mirrors_skipped', 'a_new_word', ['pub.fail.generic']],
        ['mirrors_blocked', 'signed_pack_changed', ['pub.fail.generic']],
        ['a_new_cause', '-', ['pub.fail.generic']],
    ])('undone, %s %s', (cause, reason, next) => {
        const raw = undone(cause, reason);
        expect(failureKey(raw)).toBe('pub.rotate.undone');
        // Every undone message ends with the hosting-company check: the
        // give-back of the new address may have failed (T1, R4).
        expect(keys(raw)).toEqual(['pub.rotate.undone', ...next, 'pub.rotate.undone.check']);
        const shown = ['pub.rotate.undone', ...next.filter((k) => !k.endsWith('(fold)')), 'pub.rotate.undone.check'];
        expect(lines(raw)).toEqual(shown.map((k) => EN[k]));
        expect(explainFailure(t, raw).detail).toBe(raw);
        const more = next.filter((k) => k.endsWith('(fold)')).map((k) => EN[k.replace(' (fold)', '')]);
        expect(failureBlock(t, raw)).toBe(`${explainFailure(t, raw).message}\n\n${[...more, raw].join('\n')}`);
    });

    it('undone with a tail it cannot read: what stands, then the generic sentence', () => {
        expect(lines('E_ADDRESS_MOVE_UNDONE: garbled')).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.fail.generic'],
            EN['pub.rotate.undone.check'],
        ]);
    });

    it('never says the move was undone, and the check names the hosting company (T1, R4)', () => {
        // The give-back of the new address can fail on every cause; the
        // wizard sends the same words then.
        expect(EN['pub.rotate.undone.over_budget']).not.toMatch(/undid/);
        expect(EN['pub.rotate.undone.check']).toMatch(/may still cost money/);
        expect(EN['pub.rotate.undone.check']).toMatch(/hosting company/);
    });

    it('the same inner code arriving alone still says only its own sentence', () => {
        expect(explainFailure(t, 'E_CUSTODY_LOCKED: locked').message).toBe(EN['pub.fail.locked']);
    });

    const notRecorded = (level: string, fip: string, ip: string) =>
        `E_ROTATION_NOT_RECORDED: ${level} ${fip} ${ip}: The address move stands and was not undone. Cause: db: not found`;

    it('not recorded, an L3 off a floating IP: still answers and costs money, with the address', () => {
        const raw = notRecorded('L3', 'fip-old', '203.0.113.5');
        expect(keys(raw)).toEqual(['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.people', 'pub.rotate.not_recorded.prior_fip']);
        expect(lines(raw)).toEqual([
            EN['pub.rotate.not_recorded.people'],
            EN['pub.rotate.not_recorded.prior_fip'].replace('{address}', iso('203.0.113.5')),
        ]);
        // The id is in the raw text under Details.
        expect(explainFailure(t, raw).more).toBe(EN['pub.rotate.not_recorded.l3']);
        expect(EN['pub.rotate.not_recorded.prior_fip']).toMatch(/costs money/);
        // The step and its order: release it first and people are cut off (R5).
        expect(EN['pub.rotate.not_recorded.prior_fip']).toMatch(/Remove it after people move/);
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.l3');
        expect(explainFailure(t, raw).detail).toBe(raw);
        expect(explainFailure(t, raw).detail).toContain('fip-old');
    });

    it('not recorded, an L3 off the server’s own address: it still answers', () => {
        const raw = notRecorded('L3', '-', '2001:db8::5');
        expect(keys(raw)).toEqual(['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.people', 'pub.rotate.not_recorded.prior_own (fold)']);
        expect(failureParts(t, raw).fold).toEqual([
            EN['pub.rotate.not_recorded.l3'],
            EN['pub.rotate.not_recorded.prior_own'].replace('{address}', iso('2001:db8::5')),
        ]);
    });

    it('not recorded, an L3 with no previous address known: no line about it', () => {
        expect(keys(notRecorded('L3', '-', '-'))).toEqual(['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.people']);
    });

    it.each(['L4', 'L5', 'L6', 'L1', 'L2'])('not recorded, %s (a new server): every file must be renewed', (level) => {
        const raw = notRecorded(level, '-', '-');
        expect(keys(raw)).toEqual(['pub.rotate.not_recorded.other (fold)', 'pub.renew.after_rebuild']);
        expect(lines(raw)).toEqual([EN['pub.renew.after_rebuild']]);
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.other');
    });

    it.each(['L7', 'L8'])('not recorded, %s: the relay was changed, nothing about an address', (level) => {
        const raw = notRecorded(level, '-', '-');
        expect(keys(raw)).toEqual(['pub.rotate.not_recorded.other (fold)', 'pub.rotate.not_recorded.people']);
        expect(failureKey(raw)).toBe('pub.rotate.not_recorded.other');
    });

    it('an address keeps its own order inside a Persian line (R7)', () => {
        const raw = notRecorded('L3', 'fip-old', '2001:db8::5');
        const msg = explainFailure((k) => FA[k] ?? k, raw).message;
        expect(msg).toContain(iso('2001:db8::5'));
        const leaked = explainFailure((k) => FA[k] ?? k, 'E_ADDRESS_MOVE_UNDONE: over_budget - fip-9902: x').message;
        expect(leaked).toContain(iso('fip-9902'));
    });

    it('not recorded, a tail it cannot read: what stands, generically', () => {
        expect(keys('E_ROTATION_NOT_RECORDED: ???')).toEqual(['pub.rotate.not_recorded.other (fold)', 'pub.rotate.not_recorded.people']);
    });

    it('a refresh address that may hold the update is never "not told" (review G-8)', () => {
        const five = (mirrors: string) =>
            `E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - ${mirrors}: The address move stands and was not undone. Cause: db: not found`;
        expect(keys(five('mirrors_unconfirmed'))[1]).toBe('pub.rotate.not_recorded.people');
        expect(keys(five('mirrors_none'))[1]).toBe('pub.rotate.not_recorded.not_told');
    });

    it('never promises that people were told', () => {
        expect(EN['pub.rotate.not_recorded.people']).toMatch(/may not have gone out/);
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
    const keys = (raw: string) => rotationFailureKeys(raw).map((l) => (l.fold ? `${l.key} (fold)` : l.key));
    const undone3 = (cause: string, reason: string, leaked: string, detail = 'inner words') =>
        `E_ADDRESS_MOVE_UNDONE: ${cause} ${reason} ${leaked}: The address was not changed. ${detail}`;

    it('an undone move whose new address leaked ends with its id, not the general check', () => {
        expect(lines(undone3('over_budget', '-', 'fip-9902'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.rotate.undone.leaked'].replace('{id}', iso('fip-9902')),
        ]);
        expect(explainFailure(t, undone3('over_budget', '-', 'fip-9902')).more).toBe(EN['pub.rotate.undone.over_budget']);
    });

    it('an undone move that gave its new address back has no closing line', () => {
        expect(keys(undone3('over_budget', '-', '-'))).toEqual(['pub.rotate.undone', 'pub.rotate.undone.over_budget (fold)']);
    });

    it('two words (an older app) still end with the check', () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: over_budget -: The address was not changed. x';
        expect(lines(raw).slice(-1)[0]).toBe(EN['pub.rotate.undone.check']);
    });

    it('two words followed by an inner code are not read as an id', () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: error -: E_CUSTODY_LOCKED: the key store is locked';
        expect(lines(raw).slice(-1)[0]).toBe(EN['pub.rotate.undone.check']);
    });

    it('a publish blocked by the key store says the lock step (BLOCKED-REASON-WORD, L5)', () => {
        // The line above says what failed: only the step is drawn.
        expect(lines(undone3('mirrors_blocked', 'e_custody_locked', '-'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.rotate.next.e_custody_locked'],
        ]);
        // A missing key is not a lock: its own sentence.
        expect(lines(undone3('mirrors_blocked', 'e_secret_missing', '-'))).toEqual([
            EN['pub.rotate.undone'],
            EN['pub.fail.key_missing'],
        ]);
    });

    it('a server that shows a different key, arriving alone: the sentence, and why under Details (L9)', () => {
        const raw = 'E_RELAY_KEYS_CHANGED: reality key differs';
        expect(failureParts(t, raw)).toEqual({ lines: [EN['pub.relay_keys_changed']], fold: [EN['pub.relay_keys_changed.more']], raw });
        expect(failureBlock(t, raw)).toBe(`${EN['pub.relay_keys_changed']}\n\n${EN['pub.relay_keys_changed.more']}\n${raw}`);
    });

    const nr5 = (fip: string, ip: string, note: string, mirrors: string) =>
        `E_ROTATION_NOT_RECORDED: L3 ${fip} ${ip} ${note} ${mirrors}: The address move stands. Cause: db: not found`;
    const prior = EN['pub.rotate.not_recorded.prior_kept'].replace('{address}', iso('203.0.113.5'));

    it.each([
        ['not_tried', 'not_tried', ['pub.rotate.not_recorded.unfinished']],
        ['written', '-', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.told (fold)']],
        ['-', 'mirrors_ok', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.told (fold)']],
        ['unconfirmed', '-', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.people']],
        ['not_written', '-', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.not_told']],
        ['-', 'mirrors_short', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.warn.mirrors_short']],
        ['-', '-', ['pub.rotate.not_recorded.l3 (fold)', 'pub.rotate.not_recorded.not_told']],
    ])('not recorded, note %s mirrors %s', (note, mirrors, want) => {
        const raw = nr5('fip-old', '203.0.113.5', note, mirrors);
        // Where to give it back, under Details (design 2 §2.3).
        expect(keys(raw)).toEqual([...want, 'pub.rotate.not_recorded.prior_kept', 'pub.danger.address.done.body_held_more (fold)']);
        // The old address that still costs money is always in view (floor 7).
        expect(failureParts(t, raw).lines.slice(-1)[0]).toBe(prior);
    });

    it('not recorded, five words with an IPv6 own address: every line under Details', () => {
        const raw = nr5('-', '2001:db8::5', 'written', '-');
        expect(failureParts(t, raw).lines).toEqual([]);
        expect(failureParts(t, raw).fold).toEqual([
            EN['pub.rotate.not_recorded.l3'],
            EN['pub.rotate.not_recorded.told'],
            EN['pub.rotate.not_recorded.prior_own'].replace('{address}', iso('2001:db8::5')),
        ]);
        // A screen with one line of text never shows nothing.
        expect(explainFailure(t, raw).message).toBe(failureParts(t, raw).fold.join('\n'));
    });

    it('not recorded, a rebuild rung with five words: every file must be renewed', () => {
        const raw = 'E_ROTATION_NOT_RECORDED: L4 - - - mirrors_ok: The relay was changed. Cause: x';
        expect(lines(raw)).toEqual([EN['pub.renew.after_rebuild']]);
        expect(failureBlock(t, raw)).toBe(`${EN['pub.renew.after_rebuild']}\n\n${EN['pub.rotate.not_recorded.other']}\n${raw}`);
    });

    it.each([
        ['E_ADDRESS_IS_KEPT: that address is kept', 'pub.danger.address.field.fip_kept'],
        ["E_ADDRESS_IS_STANDBY: that address is this relay's standby; nothing was changed", 'pub.danger.address.field.fip_standby'],
        ['E_RELAY_ADDRESSES_FULL: 4 addresses', 'pub.rotate.addresses_full'],
        ['E_ADDRESS_STILL_NEEDED: not confirmed out', 'pub.relays.kept.still_needed'],
        // A plain give-back after a fresh look at the download address
        // (packseen W-3): the look's word decides the line.
        ['E_ADDRESS_STILL_NEEDED: look=network: the file at the download address was not seen just now', 'pub.fresh.pack_seen.network'],
        ['E_ADDRESS_STILL_NEEDED: look=helper: x', 'pub.fresh.pack_seen.network'],
        ['E_ADDRESS_STILL_NEEDED: look=helper_too_old: x', 'pub.fail.deploy_too_old'],
        // What the look found, never the card's own step again (CT-R1,
        // OWN-1): the card, read again, carries the step.
        ['E_ADDRESS_STILL_NEEDED: look=not_found: x', 'pub.fresh.pack_seen.not_found'],
        ['E_ADDRESS_STILL_NEEDED: look=different: x', 'pub.fresh.pack_seen.different'],
        ['E_ADDRESS_STILL_NEEDED: look=too_big: x', 'pub.fresh.pack_seen.unreachable'],
        ['E_ADDRESS_STILL_NEEDED: look=redirect: x', 'pub.fresh.pack_seen.unreachable'],
        ['E_ADDRESS_STILL_NEEDED: look=wrong_answer: x', 'pub.fresh.pack_seen.unreachable'],
        ['E_ADDRESS_STILL_NEEDED: look=bad_address: x', 'pub.fresh.pack_seen.bad_address'],
        // A word this build does not know: the old line, true on every path.
        ['E_ADDRESS_STILL_NEEDED: look=a_newer_word: x', 'pub.relays.kept.still_needed'],
    ])('%s has its own sentence', (raw, key) => {
        expect(failureKey(raw)).toBe(key);
        expect(EN[key]).toBeTruthy();
    });

    it('a refused give-back never repeats the card\'s step, and never names the file step after redirect or bad_address (CT-R1)', () => {
        for (const w of ['not_found', 'different', 'too_big', 'redirect', 'wrong_answer', 'bad_address', 'network', 'helper', 'helper_too_old']) {
            expect(failureKey(`E_ADDRESS_STILL_NEEDED: look=${w}: x`)).not.toBe('pub.relays.kept.wait.pack');
        }
    });

    it('a give-back refused after the look: the line in view, the raw text with the word under Details', () => {
        const raw = 'E_ADDRESS_STILL_NEEDED: look=network: the file at the download address was not seen just now; nothing was changed';
        const f = explainFailure(t, raw);
        expect(f.message).toBe(EN['pub.fresh.pack_seen.network']);
        expect(f.message).not.toContain('look=');
        expect(f.detail).toContain('look=network');
    });
});

describe('nothing sent (wave 11 E2)', () => {
    it('only a reach code with sent=none right after it, at the start', () => {
        for (const c of ['E_HELPER_IP_STALE', 'E_RELAY_STARTING', 'E_RELAY_UNREACHABLE']) {
            expect(nothingSent(`${c}: sent=none: x`)).toBe(true);
            expect(nothingSent(new Error(`${c}: sent=none: x`))).toBe(true);
            expect(nothingSent(`${c}: x`)).toBe(false);
        }
        expect(nothingSent('E_ADDRESS_MOVE_UNDONE: E_HELPER_IP_STALE - -: x sent=none: y')).toBe(false);
        expect(nothingSent('x E_HELPER_IP_STALE: sent=none: y')).toBe(false);
        expect(nothingSent('E_RELAY_TOO_OLD: sent=none: y')).toBe(false);
        expect(nothingSent(null)).toBe(false);
    });

    it('the mark does not change which sentence a code gets', () => {
        expect(failureKey('E_HELPER_IP_STALE: sent=none: x')).toBe('pub.helper_ip.stale');
        expect(failureKey('E_RELAY_STARTING: sent=none: x')).toBe('pub.fail.relay_starting');
        expect(failureKey('E_RELAY_UNREACHABLE: sent=none: x')).toBe('pub.fail.unreachable');
    });
});

describe('server visibility codes', () => {
    it('a line that names the relay gets it from the caller', () => {
        const tt = (k: string) => (k === 'wiz.pick.fresh.extras' ? '{relay} has extra addresses. Remove them first.' : t(k));
        const f = explainFailure(tt, 'E_HAS_EXTRAS: relay 4 holds more than its server; nothing was run', { relay: 'Family' });
        expect(f.message).toBe(`${iso('Family')} has extra addresses. Remove them first.`);
        expect(f.detail).toMatch(/^E_HAS_EXTRAS/);
    });
});
