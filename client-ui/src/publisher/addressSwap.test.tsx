// The address change (L3) says who is covered, before and after the move
// (lead decision L6), keeps the facts it decided from (review S-2), and
// shows the wizard's warnings by code in the reader's language (L7).
// Driven through the real command wrappers against a fake shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { AddonRow } from './addons/addonTypes';
import type { RotateExecuteOutput } from './wizardCommands';
import srcEn from '../../../client-shared/i18n/d2-extra.en.json';

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};
const calls: string[] = [];

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        calls.push(cmd);
        const h = handlers[cmd];
        if (!h) throw `E_NOT_BUILT: ${cmd} is not mocked`;
        return h(args);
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
const { AddressSwap, consequenceAfter, consequenceBefore } = await import('./AddressSwap');
const { noteCover, noteReadable } = await import('./noteCover');
const { rotationWarningLines, KNOWN_WARNING_CODES } = await import('./rotationWarnings');
const en = (k: string) => translate('en', k);
const EN = srcEn as Record<string, string>;
const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const btn = (id: string) => byAttr(body(), 'data-button', id);

// A fixed clock: week 2900 (a Thursday in 2025), mid-week.
const NOW = 2900 * 604800 + 3 * 86400;
const WEEK = Math.floor(NOW / 604800);

function gittag(detail: Record<string, unknown>, state: AddonRow['state'] = 'ready'): AddonRow {
    return {
        id: 7,
        operator_id: 1,
        kind: 'gittag',
        state,
        provider_ids: {},
        monthly_cost_cents: 0,
        cost_currency: '',
        has_secret: true,
        detail,
        created_at_unix: NOW - 9 * 86400,
        updated_at_unix: NOW - 3600,
    };
}
const REAL = { last_ok_at_unix: NOW - 3600, last_try_at_unix: NOW - 3600, last_error: '', carried_document: true, filler_reason: '', sign_code: '', epoch: WEEK, people_before: 0, people_behind: 0 };

function out(over: Partial<RotateExecuteOutput> = {}): RotateExecuteOutput {
    return { summary: 'ok', warnings: [], warning_codes: [], warning_reasons: [], note_outcome: '', note_reason: '', prior_address_still_serves: null, ...over };
}

let ledger: AddonRow[] = [];
let rotate: RotateExecuteOutput = out();
beforeEach(() => {
    calls.length = 0;
    ledger = [];
    rotate = out();
    handlers = {
        wizard_addons_list: () => ledger,
        wizard_rotate_execute: () => rotate,
    };
});

async function mountSwap(props: { mirrorsInPack?: number; fip?: string; everyoneFile?: boolean; googleOnly?: boolean; onDone?: () => void; fa?: boolean } = {}) {
    return rig.mount(
        <AddressSwap
            t={props.fa ? (k: string) => translate('fa', k) : en}
            locale={props.fa ? 'fa' : 'en'}
            operatorId={1}
            relayLabel="Family relay"
            currentFloatingIpId={props.fip ?? 'fip-1'}
            canReserve
            mirrorsInPack={props.mirrorsInPack ?? 0}
            liveRecipients={3}
            everyoneFile={props.everyoneFile}
            googleOnly={props.googleOnly}
            now={() => NOW}
            runMgmt={async (fn) => {
                await fn();
                return true;
            }}
            onDone={props.onDone ?? (() => {})}
        />,
    );
}

async function openSheet() {
    await rig.click(btn('address-change'));
    await rig.settle();
}

describe('the confirm sheet: three cases (L6)', () => {
    it('refresh addresses in the pack: the self-heal sentence', async () => {
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('self_heal');
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.self_heal'));
    });

    it('no refresh address, a real GitHub note: who is covered, and the people behind', async () => {
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 2 })];
        await mountSwap();
        await openSheet();
        const c = tid('address-consequence')!;
        expect(c.getAttribute('data-case')).toBe('note');
        expect(c.textContent).toContain(en('pub.danger.address.confirm.note_heal'));
        expect(c.textContent).not.toContain(en('pub.danger.address.confirm.no_self_heal'));
        expect(tid('address-note-behind')?.textContent).toBe(en('pub.danger.address.note_behind').replace('{n}', '2'));
    });

    it('one person behind has its own sentence', async () => {
        ledger = [gittag({ ...REAL, people_before: 0, people_behind: 1 })];
        await mountSwap();
        await openSheet();
        expect(tid('address-note-behind')?.textContent).toBe(en('pub.danger.address.note_behind.one'));
    });

    it('nobody before the switch and nobody behind: everyone added one by one is covered', async () => {
        ledger = [gittag(REAL)];
        await mountSwap({ everyoneFile: true });
        await openSheet();
        const c = tid('address-consequence')!;
        expect(c.textContent).toContain(en('pub.danger.address.confirm.note_heal_all'));
        expect(tid('address-note-behind')).toBeNull();
        // The file for everyone never reads the note.
        expect(c.textContent).toContain(en('pub.danger.address.note_everyone'));
    });

    it('when the screen cannot tell, the old no-self-heal sentence stays', async () => {
        const cases: Record<string, AddonRow[]> = {
            'no row': [],
            'switch not ready': [gittag(REAL, 'building')],
            'last write failed': [gittag({ ...REAL, last_error: 'network', last_try_at_unix: NOW - 60 })],
            'filler note': [gittag({ ...REAL, carried_document: false, filler_reason: 'no_document' })],
            'signing failed': [gittag({ ...REAL, sign_code: 'io' })],
            'note too old for phones': [gittag({ ...REAL, epoch: WEEK - 2 })],
            'row from an older build (no week)': [gittag({ ...REAL, epoch: undefined })],
        };
        for (const [why, rows] of Object.entries(cases)) {
            ledger = rows;
            await mountSwap();
            await openSheet();
            expect(tid('address-consequence')?.getAttribute('data-case'), why).toBe('no_self_heal');
            expect(tid('address-consequence')?.textContent, why).toBe(en('pub.danger.address.confirm.no_self_heal'));
            await rig.unmountAll();
        }
        // A row that cannot be read is "cannot tell" too.
        handlers.wizard_addons_list = () => {
            throw 'E_NOT_BUILT';
        };
        await mountSwap();
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('no_self_heal');
    });

    it('a first move with nothing to tell people does not say the files stop working (S-8)', async () => {
        await mountSwap({ fip: '' });
        await openSheet();
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.no_self_heal_kept'));
        expect(EN['pub.danger.address.confirm.no_self_heal_kept']).not.toMatch(/stops working/);
    });

    it('the move cannot be pressed before the GitHub row has answered', async () => {
        let answer: (rows: AddonRow[]) => void = () => {};
        handlers.wizard_addons_list = () => new Promise<AddonRow[]>((r) => (answer = r));
        await mountSwap();
        await openSheet();
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        const { act } = await import('react');
        await act(async () => answer([gittag(REAL)]));
        await rig.settle();
        expect(btn('address-change-go')?.getAttribute('disabled') ?? null).toBeNull();
    });
});

describe('the result follows what happened (L6, S-2, S-8)', () => {
    it('the result keeps the facts the confirm sheet used, not the live prop (S-2)', async () => {
        // Refresh addresses added after the files were handed out: the
        // parent re-reads mirrorsInPack after the move, from the pack the
        // move has just signed, and it becomes 2.
        const { useState } = await import('react');
        function Parent() {
            const [mirrors, setMirrors] = useState(0);
            return (
                <AddressSwap
                    t={en}
                    operatorId={1}
                    relayLabel="Family relay"
                    currentFloatingIpId="fip-1"
                    canReserve
                    mirrorsInPack={mirrors}
                    liveRecipients={3}
                    now={() => NOW}
                    runMgmt={async (fn) => {
                        await fn();
                        return true;
                    }}
                    onDone={() => setMirrors(2)}
                />
            );
        }
        await rig.mount(<Parent />);
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('no_self_heal');
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('no_self_heal');
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.no_self_heal'));
        expect(tid('address-outcome')?.textContent).not.toContain(en('pub.danger.address.done.self_heal'));
    });

    it('note written: the covered people find it themselves; the count comes from the row read after', async () => {
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 0 })];
        rotate = out({ note_outcome: 'written' });
        await mountSwap({ fip: '' });
        await openSheet();
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 3 })];
        await rig.click(btn('address-change-go'));
        await rig.settle();
        const o = tid('address-outcome')!;
        expect(o.getAttribute('data-case')).toBe('note_written');
        expect(o.textContent).toContain(en('pub.danger.address.done.note_heal'));
        expect(tid('address-note-behind')?.textContent).toBe(en('pub.danger.address.note_behind').replace('{n}', '3'));
    });

    it('note not written: no promise, and the coded warning in plain words with its next step', async () => {
        ledger = [gittag(REAL)];
        rotate = out({
            note_outcome: 'not_written',
            note_reason: 'missing_permission',
            warnings: ['the GitHub note was not written: missing_permission'],
            warning_codes: ['note_not_written'],
            warning_reasons: ['missing_permission'],
        });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('note_pending');
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.note_pending'));
        const w = tid('rotation-warning')!;
        expect(w.getAttribute('data-code')).toBe('note_not_written');
        expect(w.textContent).toContain(en('pub.rotate.warn.note_not_written'));
        expect(w.textContent).toContain(en('pub.addons.err.E_GITTAG_REFUSED'));
        // The raw English is not on the screen.
        expect(tid('rotation-warnings')?.textContent).not.toContain('missing_permission');
        expect(tid('rotation-warnings')?.textContent).toContain(en('pub.danger.address.done.warnings'));
    });

    it('with refresh addresses, "published" only when no refresh address fell short', async () => {
        rotate = out({ warnings: ['only 1 of 2 took it'], warning_codes: ['mirrors_short'], warning_reasons: ['e_secret_missing'] });
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('self_heal_short');
        expect(tid('address-outcome')?.textContent).not.toContain(en('pub.danger.address.done.self_heal'));
        expect(tid('rotation-warning-next')?.textContent).toBe(en('pub.rotate.next.e_secret_missing'));
        await rig.unmountAll();
        rotate = out();
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.self_heal'));
    });

    it('Google channel only: no download address step (S-15)', async () => {
        await mountSwap({ mirrorsInPack: 1, googleOnly: true });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.self_heal_google'));
        expect(EN['pub.danger.address.done.self_heal_google']).not.toMatch(/download address|Keep files working/);
    });

    it('a first move with no cover: the old address still answers, the files never learn the new one', async () => {
        rotate = out({ prior_address_still_serves: '203.0.113.24' });
        await mountSwap({ fip: '' });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.no_self_heal_kept'));
    });

    it('the pure rules', () => {
        const row = gittag(REAL);
        expect(consequenceBefore({ mirrors: 2, row: null }, NOW).k).toBe('self_heal');
        expect(consequenceBefore({ mirrors: 0, row }, NOW).k).toBe('note');
        expect(consequenceBefore({ mirrors: 0, row: null }, NOW).k).toBe('no_self_heal');
        for (const o of ['unconfirmed', 'not_written', 'not_signed']) {
            expect(consequenceAfter({ mirrors: 0, row }, out({ note_outcome: o }), null, NOW).k, o).toBe('note_pending');
        }
        // A switch that was on but not covering: a written note still covers
        // the files made after it went on.
        const filler = gittag({ ...REAL, carried_document: false, filler_reason: 'no_document' });
        expect(consequenceAfter({ mirrors: 0, row: filler }, out({ note_outcome: 'written' }), null, NOW).k).toBe('note_written');
        expect(consequenceAfter({ mirrors: 0, row: filler }, out({ note_outcome: 'not_written' }), null, NOW).k).toBe('no_self_heal');
        // No switch: no word from the wizard, no cover.
        expect(consequenceAfter({ mirrors: 0, row: null }, out({ note_outcome: '' }), null, NOW).k).toBe('no_self_heal');
        // Refresh addresses: self-heal only when the pack signed by the move
        // still names some (REV2-2); nothing until that is read.
        expect(consequenceAfter({ mirrors: 2, row: null }, out(), null, NOW, 2).k).toBe('self_heal');
        expect(consequenceAfter({ mirrors: 2, row: null }, out(), null, NOW, 0).k).toBe('no_self_heal');
        expect(consequenceAfter({ mirrors: 2, row: null }, out(), null, NOW, null).k).toBe('reading');
        expect(consequenceAfter({ mirrors: 0, row: null }, out(), null, NOW, 2).k).toBe('no_self_heal');
    });

    it('2 refresh addresses before, 0 in the pack the move signed: no "a fresh note was published" (REV2-2)', async () => {
        // A refresh address was removed since the last signing; the wizard
        // published nothing and sent no warning code. The parent re-reads
        // mirrorsInPack after the move and it becomes 0.
        handlers.wizard_freshness_status = () => ({ mirrors_in_pack: [] });
        const { useState } = await import('react');
        function Parent() {
            const [mirrors, setMirrors] = useState(2);
            return (
                <AddressSwap
                    t={en}
                    operatorId={1}
                    relayLabel="Family relay"
                    currentFloatingIpId="fip-1"
                    canReserve
                    mirrorsInPack={mirrors}
                    liveRecipients={3}
                    now={() => NOW}
                    runMgmt={async (fn) => {
                        await fn();
                        return true;
                    }}
                    onDone={() => setMirrors(0)}
                />
            );
        }
        await rig.mount(<Parent />);
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('self_heal');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('no_self_heal');
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.no_self_heal'));
        expect(tid('address-outcome')?.textContent).not.toContain(en('pub.danger.address.done.self_heal'));
    });

    it('the pack read after the move decides even when the parent has not re-read yet (REV2-2)', async () => {
        handlers.wizard_freshness_status = () => ({ mirrors_in_pack: [] });
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('no_self_heal');
        await rig.unmountAll();
        handlers.wizard_freshness_status = () => ({ mirrors_in_pack: ['https://a.example/f.json', 'https://b.example/f.json'] });
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.self_heal'));
    });

    it('a note the wizard says was written counts also when the row could not be read at open (REV2-8)', async () => {
        handlers.wizard_addons_list = () => {
            throw 'E_NOT_BUILT';
        };
        rotate = out({ note_outcome: 'written' });
        await mountSwap();
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('no_self_heal');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        const o = tid('address-outcome')!;
        expect(o.getAttribute('data-case')).toBe('note_written');
        // The counts are unknown: never "everyone you added one by one".
        expect(o.textContent).toContain(en('pub.danger.address.done.note_heal'));
        expect(o.textContent).not.toContain(en('pub.danger.address.done.note_heal_all'));
        expect(consequenceAfter({ mirrors: 0, row: null }, out({ note_outcome: 'written' }), null, NOW).k).toBe('note_written');
    });

    it('the count of people behind is in Persian digits in Persian (REV2-13)', async () => {
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 3 })];
        await mountSwap({ fa: true });
        await openSheet();
        const line = tid('address-note-behind')!.textContent ?? '';
        expect(line).toContain('۳');
        expect(line).not.toMatch(/[0-9]/);
    });
});

describe('a failed move says what stands (M1, M2)', () => {
    // The page's runMgmt, as PublisherRecipientsPage has it: the raw error
    // to onRaw, then the explanation and the raw words in one block.
    async function mountFailing(onDone: () => void) {
        const { failureBlock } = await import('./failureText');
        return rig.mount(
            <AddressSwap
                t={en}
                operatorId={1}
                relayLabel="Family relay"
                currentFloatingIpId="fip-1"
                canReserve
                mirrorsInPack={0}
                liveRecipients={3}
                now={() => NOW}
                runMgmt={async (fn, setErr, onRaw) => {
                    setErr(null);
                    try {
                        await fn();
                        return true;
                    } catch (e) {
                        onRaw?.(e);
                        setErr(failureBlock(en, e));
                        return false;
                    }
                }}
                onDone={onDone}
            />,
        );
    }

    it('undone for a locked key store: not changed, then the unlock sentence, then the raw words', async () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: E_CUSTODY_LOCKED -: The address was not changed. E_CUSTODY_LOCKED: unlock first';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mountFailing(() => done++);
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        const text = tid('address-error')?.textContent ?? '';
        expect(text).toBe(`${en('pub.rotate.undone')}\n${en('pub.fail.locked')}\n${en('pub.rotate.undone.check')}\n\n${raw}`);
        expect(tid('address-outcome')).toBeNull();
        // Nothing changed: the page has nothing to re-read.
        expect(done).toBe(0);
    });

    it('a move that stands but was not recorded: the page re-reads the relay', async () => {
        const raw = 'E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5: The address move stands. Cause: db';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mountFailing(() => done++);
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        const text = tid('address-error')?.textContent ?? '';
        expect(text.startsWith(en('pub.rotate.not_recorded.l3'))).toBe(true);
        expect(text).toContain('203.0.113.5');
        expect(text).toContain('fip-old');
        expect(text.endsWith(raw)).toBe(true);
        expect(done).toBe(1);
        // The move is made: no second press (it would reserve one more
        // address), and no question about a move that already happened.
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        expect(tid('address-consequence')).toBeNull();
        expect(btn('address-change-cancel')?.textContent).toBe(en('common.close'));
    });

    it('an ordinary failure leaves the sheet as it was, so the person can try again', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_RELAY_UNREACHABLE: dial tcp: i/o timeout';
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(btn('address-change-go')?.getAttribute('disabled') ?? null).toBeNull();
        expect(tid('address-consequence')).not.toBeNull();
    });
});

describe('note readability is the week, not 14 days (S-18)', () => {
    it('a note of week e is found in weeks e and e+1 only', () => {
        expect(noteReadable({ epoch: WEEK, last_ok_at_unix: NOW }, NOW).readable).toBe(true);
        expect(noteReadable({ epoch: WEEK - 1, last_ok_at_unix: NOW - 8 * 86400 }, NOW).readable).toBe(true);
        // Written 9 days ago, two weeks back: a 14-day test would call it found.
        expect(noteReadable({ epoch: WEEK - 2, last_ok_at_unix: NOW - 9 * 86400 }, NOW).readable).toBe(false);
        // No week on the row: the 14-day fallback.
        expect(noteReadable({ last_ok_at_unix: NOW - 13 * 86400 }, NOW)).toEqual({ readable: true, exact: false });
        expect(noteReadable({ epoch: 0, last_ok_at_unix: NOW - 15 * 86400 }, NOW)).toEqual({ readable: false, exact: false });
        expect(noteCover(gittag({ ...REAL, epoch: WEEK - 1 }), NOW)).not.toBeNull();
    });
});

describe('warning codes (L7)', () => {
    it('every known code has an English sentence; unknown and empty codes are raw', () => {
        for (const c of KNOWN_WARNING_CODES) expect(EN[`pub.rotate.warn.${c}`], c).toBeTruthy();
        const lines = rotationWarningLines(en, {
            warnings: ['raw one', 'raw two', 'not released'],
            warning_codes: ['', 'some_future_code', 'prior_address_not_released'],
            warning_reasons: ['', '', 'fip-12345'],
        });
        expect(lines[0]).toEqual({ code: '', text: 'raw one', raw: true });
        expect(lines[1]).toEqual({ code: 'some_future_code', text: 'raw two', raw: true });
        expect(lines[2].raw).toBe(false);
        // The id is isolated so it keeps its order in a Persian line (R7).
        expect(lines[2].text).toBe(en('pub.rotate.warn.prior_address_not_released').replace('{id}', '\u2068fip-12345\u2069'));
    });

    it('a raw warning is drawn left to right; an older app with no codes is all raw', async () => {
        rotate = out({ warnings: ['release: 409 conflict'] as string[], warning_codes: undefined, warning_reasons: undefined });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        const w = tid('rotation-warning')!;
        expect(w.textContent).toBe('release: 409 conflict');
        expect(byAttr(w, 'data-raw', 'true')?.getAttribute('dir')).toBe('ltr');
    });

    it('next steps by reason: pack_missing and helper_too_old are never "try again"', () => {
        const line = (code: string, reason: string) =>
            rotationWarningLines(en, { warnings: ['x'], warning_codes: [code], warning_reasons: [reason] })[0];
        expect(line('note_not_signed', 'pack_missing').next).toBe(en('pub.addons.gittag.pack_missing'));
        expect(line('note_not_signed', 'helper_too_old').next).toBe(en('pub.addons.err.E_DEPLOY_TOO_OLD'));
        expect(line('note_not_signed', 'pack_too_big').next).toBe(en('pub.addons.gittag.next.pack_too_big'));
        expect(line('note_not_signed', 'io').next).toBe(en('pub.rotate.next.retry'));
        expect(line('note_write_unconfirmed', 'network').next).toBe(en('pub.rotate.next.retry'));
        expect(line('note_not_written', 'repo_archived').next).toBe(en('pub.addons.gittag.err.repo_archived'));
        expect(line('mirrors_skipped', 'no_pack_url').next).toBe(en('pub.fresh.skipped.no_pack_url'));
        expect(line('mirrors_skipped', 'too_few_providers').next).toBe(en('pub.fresh.skipped.too_few_providers'));
        expect(line('mirrors_short', 'e_custody_locked').next).toBe(en('pub.rotate.next.e_custody_locked'));
        expect(line('mirrors_short', '').next).toBe(en('pub.rotate.next.mirrors_short'));
    });

    it('the download-address step names the page, not "above" (REV2-12)', () => {
        // It is also the next step on the address result sheet.
        expect(EN['pub.fresh.skipped.no_pack_url']).not.toMatch(/above/);
        expect(EN['pub.fresh.skipped.no_pack_url']).toContain(`“${EN['pub.keep.title']}”`);
        // The switch helps files made after it, not the ones already out.
        expect(EN['pub.keep.what']).toMatch(/get a file after that/);
    });

    it('the warnings title is plural-safe (S-20)', () => {
        expect(EN['pub.danger.address.done.warnings']).not.toMatch(/^One thing/);
        expect(EN['pub.danger.rebuild.done.warnings']).not.toMatch(/^One thing/);
    });
});

describe('the rebuild confirm does not promise repair without new files (S-3)', () => {
    it('by_hand_fresh says every person needs a new file', () => {
        const s = EN['pub.danger.rebuild.confirm.by_hand_fresh'];
        expect(s).toMatch(/every person needs a new file/);
        expect(s).not.toMatch(/on their own|without handing files/);
    });
});

// Design-2G S2: an old address Daal kept because the update naming the
// new one is not confirmed out. It still answers and bills, so the sheet
// never says the old one no longer serves.
describe('the result when the old address was kept', () => {
    it('the first line is the kept line with the address, and "no longer serves" is absent', async () => {
        rotate = out({ prior_address_kept: '198.51.100.40', prior_address_kept_why: 'note_unconfirmed', note_outcome: 'unconfirmed', note_reason: 'network' });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        const first = tid('address-done-first')?.textContent ?? '';
        expect(first).toBe(en('pub.danger.address.done.body_held').replace('{ip}', '⁨198.51.100.40⁩'));
        expect(body().textContent).not.toContain(en('pub.danger.address.done.body'));
        expect(btn('address-held-details')).toBeTruthy();
    });

    it('an older app without the member: as before', async () => {
        rotate = out();
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-done-first')?.textContent).toBe(en('pub.danger.address.done.body'));
        expect(btn('address-held-details')).toBeNull();
    });

    it('the confirm sheet line about the old address stays short (screen-text rule)', () => {
        expect(EN['pub.danger.address.confirm.old_ip'].split(/\s+/).length).toBeLessThanOrEqual(12);
        expect(EN['pub.danger.address.done.body_held'].split(/\s+/).length).toBeLessThanOrEqual(12);
    });
});
