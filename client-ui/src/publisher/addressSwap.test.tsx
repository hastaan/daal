// The address change (L3) says who is covered, before and after the move
// (lead decision L6), keeps the facts it decided from (review S-2), and
// shows the wizard's warnings by code in the reader's language (L7).
// Driven through the real command wrappers against a fake shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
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
const { noteCover, noteReadable, notePeopleCount } = await import('./noteCover');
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

async function mountSwap(props: { mirrorsInPack?: number; fip?: string; everyoneFile?: boolean; googleOnly?: boolean; onDone?: () => void; fa?: boolean; canReserve?: boolean; live?: number; canBind?: boolean | null; opts?: unknown[] } = {}) {
    return rig.mount(
        <AddressSwap
            t={props.fa ? (k: string) => translate('fa', k) : en}
            locale={props.fa ? 'fa' : 'en'}
            operatorId={1}
            relayLabel="Family relay"
            currentFloatingIpId={props.fip ?? 'fip-1'}
            canReserve={props.canReserve ?? true}
            canBindAddress={props.canBind}
            mirrorsInPack={props.mirrorsInPack ?? 0}
            liveRecipients={props.live ?? 3}
            everyoneFile={props.everyoneFile}
            googleOnly={props.googleOnly}
            now={() => NOW}
            runMgmt={async (fn, _setErr, _onRaw, opts) => {
                props.opts?.push(opts);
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
/** Opens the sheet's one "Details" fold (closed by default). */
async function openDetails(id = 'address-details') {
    expect(btn(id)?.getAttribute('aria-expanded'), id).toBe('false');
    await rig.click(btn(id));
    await rig.settle();
}
const n = (k: string, v: number) => en(k).replace('{n}', String(v));

describe('W3-11: a relay that cannot bind an address', () => {
    it('the button is off and the line says why; unknown leaves it on', async () => {
        await mountSwap({ canBind: false });
        expect(btn('address-change')?.getAttribute('disabled')).not.toBeNull();
        expect(body().textContent).toContain(en('pub.danger.address.unavailable.too_old'));
        await rig.unmountAll();
        await mountSwap({ canBind: null });
        expect(btn('address-change')?.getAttribute('disabled')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.danger.address.unavailable.too_old'));
    });

    it('REBUILD-AUTO-RETRY: an address move is never run twice by itself', async () => {
        const opts: unknown[] = [];
        await mountSwap({ opts });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(opts).toEqual([{ autoRetry: false }]);
    });
});

describe('the confirm sheet: three cases (L6)', () => {
    it('refresh addresses in the pack: the self-heal sentence', async () => {
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('self_heal');
        // Not Google alone: apps update once the new file is at the
        // download address, the disguise sheet's line (PV-14).
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.rotate_tls.confirm.body_fresh'));
    });

    it('refresh addresses through Google alone: apps find the new address themselves (PV-14)', async () => {
        await mountSwap({ mirrorsInPack: 1, googleOnly: true });
        await openSheet();
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.self_heal'));
    });

    it('no refresh address, a real GitHub note: the number is a ceiling when the two counts may overlap (DA-1, L10)', async () => {
        // 1 before the switch, 2 behind, 3 on the relay: between 2 and 3.
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 2 })];
        // A first move: the old address still answers.
        await mountSwap({ fip: '', everyoneFile: true });
        await openSheet();
        const c = tid('address-consequence')!;
        expect(c.getAttribute('data-case')).toBe('note');
        expect(c.textContent).toBe(`${n('pub.danger.address.confirm.note_heal', 3)} ${en('pub.danger.address.note_everyone')}`);
        // "Up to": never the amber count element.
        expect(tid('address-note-behind')).toBeNull();
        expect(EN['pub.danger.address.confirm.note_heal']).toMatch(/^Up to \{n\} /);
        await openDetails();
        expect(body().textContent).toContain(en('pub.danger.address.note_who'));
    });

    it('the same with the number known: the exact count, as the count line (DA-1, L10)', async () => {
        // 1 before, 2 behind, 2 on the relay: the two groups overlap, 2 exactly.
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 2 })];
        await mountSwap({ fip: '', everyoneFile: true, live: 2 });
        await openSheet();
        expect(tid('address-note-behind')?.textContent).toBe(n('pub.danger.address.note_behind', 2));
        expect(tid('address-consequence')?.textContent).toBe(
            `${n('pub.danger.address.note_behind', 2)} ${en('pub.danger.address.note_everyone')}`,
        );
    });

    it('the same on a later move: the number of people who may lose the connection', async () => {
        ledger = [gittag({ ...REAL, people_before: 0, people_behind: 1 })];
        await mountSwap();
        await openSheet();
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.no_self_heal.one'));
        expect(tid('address-note-behind')?.textContent).toBe(en('pub.danger.address.confirm.no_self_heal.one'));
        await rig.unmountAll();
        // A ceiling says "may" too.
        ledger = [gittag({ ...REAL, people_before: 1, people_behind: 2 })];
        await mountSwap();
        await openSheet();
        expect(tid('address-note-behind')?.textContent).toBe(n('pub.danger.address.confirm.no_self_heal', 3));
        expect(EN['pub.danger.address.confirm.note_some_cut']).toBeUndefined();
    });

    it('a GitHub row that does not cover everyone, with nobody on the relay: the zero line, never "Up to 0" (DA2-2)', async () => {
        ledger = [gittag({ ...REAL, people_before: 2, people_behind: 1 })];
        await mountSwap({ live: 0, everyoneFile: true });
        await openSheet();
        expect(tid('address-consequence')?.getAttribute('data-case')).toBe('note');
        expect(tid('address-consequence')?.textContent).toBe(
            `${en('pub.danger.address.confirm.count_none')} ${en('pub.danger.address.note_everyone')}`,
        );
        expect(tid('address-note-behind')).toBeNull();
        await openDetails();
        expect(body().textContent).not.toContain(en('pub.danger.address.note_who'));
    });

    it('the number: exact where the counts allow it, else a ceiling, never above the people on the relay', () => {
        expect(notePeopleCount({ before: 1, behind: 2 }, 2)).toEqual({ n: 2, exact: true });
        expect(notePeopleCount({ before: 1, behind: 2 }, 3)).toEqual({ n: 3, exact: false });
        expect(notePeopleCount({ before: 1, behind: 2 }, 9)).toEqual({ n: 3, exact: false });
        expect(notePeopleCount({ before: 0, behind: 2 }, 9)).toEqual({ n: 2, exact: true });
        expect(notePeopleCount({ before: 4, behind: 0 }, 9)).toEqual({ n: 4, exact: true });
        // Counts that do not fit the people on the relay (an older build's
        // row): the ceiling, never an exact number (PV-11).
        expect(notePeopleCount({ before: 5, behind: 1 }, 3)).toEqual({ n: 3, exact: false });
        expect(notePeopleCount({ before: 5, behind: 0 }, 3)).toEqual({ n: 3, exact: false });
        expect(notePeopleCount({ before: 3, behind: 0 }, 3)).toEqual({ n: 3, exact: true });
        // Counts not known (no row read): everyone on the relay, as a ceiling.
        expect(notePeopleCount({ before: 0, behind: 0 }, 3)).toEqual({ n: 3, exact: false });
        // Nobody on the relay: no number at all.
        expect(notePeopleCount({ before: 2, behind: 1 }, 0)).toBeNull();
    });

    it('nobody before the switch and nobody behind: only the file for everyone is left to say', async () => {
        ledger = [gittag(REAL)];
        await mountSwap({ everyoneFile: true });
        await openSheet();
        const c = tid('address-consequence')!;
        // The file for everyone never reads the note.
        expect(c.textContent).toBe(en('pub.danger.address.note_everyone'));
        expect(tid('address-note-behind')).toBeNull();
        await rig.unmountAll();
        // Without a file for everyone: apps manage alone.
        await mountSwap();
        await openSheet();
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.note_heal_all'));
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
            expect(tid('address-consequence')?.textContent, why).toBe(n('pub.danger.address.confirm.no_self_heal', 3));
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
        expect(tid('address-note-behind')?.textContent).toBe(n('pub.danger.address.note_behind', 3));
        expect(EN['pub.danger.address.note_behind']).not.toMatch(/stops working|lose/);
        await openDetails();
        expect(body().textContent).toContain(en('pub.danger.address.confirm.old_ip_primary'));
    });

    it('where Daal rents the address: the cost is in view, the optional fields under a closed Details', async () => {
        await mountSwap();
        await openSheet();
        // Floor 2: pressing the button rents an address.
        expect(tid('address-cost')?.textContent).toBe(en('pub.danger.address.confirm.cost'));
        const inputs = () => all(body(), (x) => x.nodeName === 'INPUT');
        expect(inputs()).toHaveLength(0);
        expect(body().textContent).not.toContain(en('pub.danger.address.field.fip_help'));
        await openDetails();
        expect(inputs()).toHaveLength(2);
        expect(body().textContent).toContain(en('pub.danger.address.confirm.old_ip'));
        expect(body().textContent).toContain(en('pub.danger.address.field.fip_help'));
        expect(body().textContent).toContain(en('pub.danger.address.field.reason'));
    });

    it('where Daal cannot rent one: the id field stays in view, no cost line, its help under Details', async () => {
        await mountSwap({ canReserve: false });
        await openSheet();
        expect(tid('address-cost')).toBeNull();
        expect(all(body(), (x) => x.nodeName === 'INPUT')).toHaveLength(1);
        expect(body().textContent).toContain(en('pub.danger.address.field.fip'));
        // Empty field: nothing to move onto.
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        await openDetails();
        expect(body().textContent).toContain(en('pub.danger.address.field.fip_help_manual'));
    });

    it('nobody holds a file: the zero line, and one person has its own count', async () => {
        await mountSwap({ live: 0 });
        await openSheet();
        expect(tid('address-consequence')?.textContent).toBe(en('pub.danger.address.confirm.count_none'));
        await rig.unmountAll();
        await mountSwap({ live: 1 });
        await openSheet();
        expect(tid('address-note-behind')?.textContent).toBe(en('pub.danger.address.confirm.no_self_heal.one'));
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
        expect(tid('address-outcome')?.textContent).toBe(n('pub.danger.address.note_behind', 3));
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
        // 1 before, 3 behind, 3 on the relay: exactly 3 (DA-1, L10).
        expect(o.textContent).toBe(n('pub.danger.address.note_behind', 3));
        expect(tid('address-note-behind')?.textContent).toBe(n('pub.danger.address.note_behind', 3));
        // People must act, so where the old address went is in view.
        expect(tid('address-done-first')?.textContent).toBe(en('pub.danger.address.done.body'));
        await openDetails('address-done-details');
        expect(body().textContent).toContain(en('pub.danger.address.note_who'));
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
        // The next step is in view; what went wrong is under Details.
        const w = tid('rotation-warning')!;
        expect(w.getAttribute('data-code')).toBe('note_not_written');
        expect(w.textContent).toBe(en('pub.addons.err.E_GITTAG_REFUSED'));
        expect(body().textContent).not.toContain(en('pub.rotate.warn.note_not_written'));
        // The raw English is not on the screen, and there is no heading.
        expect(body().textContent).not.toContain('missing_permission');
        await openDetails('address-done-details');
        expect(tid('rotation-warning-more')?.textContent).toBe(en('pub.rotate.warn.note_not_written'));
    });

    it('"Daal tries again" is under Details; an address that still costs money is in view', async () => {
        ledger = [gittag(REAL)];
        rotate = out({
            note_outcome: 'unconfirmed',
            warnings: ['the note write is not confirmed', 'release failed'],
            warning_codes: ['note_write_unconfirmed', 'prior_address_not_released'],
            warning_reasons: ['network', 'fip-77'],
        });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(body().textContent).not.toContain(en('pub.rotate.next.retry'));
        const w = tid('rotation-warning')!;
        expect(w.getAttribute('data-code')).toBe('prior_address_not_released');
        expect(w.textContent).toBe(en('pub.rotate.warn.prior_address_not_released').replace('{id}', '\u2068fip-77\u2069'));
        await openDetails('address-done-details');
        expect(body().textContent).toContain(en('pub.rotate.next.retry'));
        expect(body().textContent).toContain(en('pub.rotate.warn.note_write_unconfirmed'));
    });

    it('with refresh addresses, "published" only when no refresh address fell short', async () => {
        rotate = out({ warnings: ['only 1 of 2 took it'], warning_codes: ['mirrors_short'], warning_reasons: ['e_secret_missing'] });
        await mountSwap({ mirrorsInPack: 2 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('self_heal_short');
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.done.self_heal_short'));
        expect(tid('rotation-warning-next')?.textContent).toBe(en('pub.rotate.next.e_secret_missing'));
        // The state line says it: the warning's own sentence is not drawn again.
        expect(tid('rotation-warning-more')).toBeNull();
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

    it('a first move with no cover: the count in view, the old address that still answers under Details', async () => {
        rotate = out({ prior_address_still_serves: '203.0.113.24' });
        await mountSwap({ fip: '', everyoneFile: true });
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('address-outcome')?.textContent).toBe(`${n('pub.danger.address.note_behind', 3)} ${en('pub.danger.address.note_everyone')}`);
        expect(tid('address-done-first')).toBeNull();
        await openDetails('address-done-details');
        expect(tid('address-done-first')?.textContent).toBe(en('pub.danger.address.done.body_kept').replace('{ip}', '\u2068203.0.113.24\u2069'));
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
        expect(tid('address-outcome')?.textContent).toBe(n('pub.danger.address.note_behind', 3));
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
        // The counts are unknown: never "everyone you added one by one";
        // the ceiling of the people on the relay.
        expect(o.textContent).toContain(n('pub.danger.address.done.note_heal', 3));
        expect(tid('address-note-behind')).toBeNull();
        expect(o.textContent).not.toContain(en('pub.danger.address.done.note_heal_all'));
        expect(consequenceAfter({ mirrors: 0, row: null }, out({ note_outcome: 'written' }), null, NOW).k).toBe('note_written');
    });

    it('note written with nobody on the relay: no people line, no "Up to 0" (DA2-2)', async () => {
        ledger = [gittag({ ...REAL, people_before: 2, people_behind: 1 })];
        rotate = out({ note_outcome: 'written' });
        await mountSwap({ live: 0 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        const o = tid('address-outcome')!;
        expect(o.getAttribute('data-case')).toBe('note_written');
        expect(o.textContent).toBe('');
        expect(body().textContent).not.toContain(en('pub.danger.address.note_who'));
    });

    it('the count of people is in Persian digits in Persian (REV2-13)', async () => {
        await mountSwap({ fa: true, fip: '' });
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

    it('undone for a locked Daal: not changed, the step and the money line in view; the raw words under Details (OW-11, L5)', async () => {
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
        // No retry can fix a locked Daal: its step stays in view (L5).
        // "Not changed" is the title, not a red line (OE2-03).
        expect(text).toBe(`${en('pub.rotate.next.e_custody_locked')}\n${en('pub.rotate.undone.check')}`);
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(body().textContent).not.toContain(en('pub.rotate.undone'));
        expect(body().textContent).not.toContain(en('pub.danger.address.confirm.title').replace('{relay}', 'Family relay'));
        // The raw words are under Details, with the confirm's own lines.
        expect(body().textContent).not.toContain('unlock first');
        // The generic locked line is not drawn beside the step (the two
        // read the same today, so: the sentence once).
        expect((body().textContent ?? '').split(en('pub.fail.locked')).length - 1).toBe(1);
        // After a failed press the cost line is not drawn again (L11).
        expect(tid('address-cost')).toBeNull();
        // A second press cannot fix a lock: no button that rents again,
        // and the other button closes (ADDR-UNDONE-BUTTON, CT-R4).
        expect(btn('address-change-go')).toBeNull();
        expect(btn('address-change-cancel')?.textContent).toBe(en('common.close'));
        await openDetails();
        expect(tid('address-error-more')).toBeNull();
        expect(byAttr(body(), 'data-raw', 'true')?.textContent).toBe(raw);
        expect(byAttr(body(), 'data-raw', 'true')?.getAttribute('dir')).toBe('ltr');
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
        // What may not have happened, and the old address that still costs money.
        expect(text).toBe(
            `${en('pub.rotate.not_recorded.people')}\n${en('pub.rotate.not_recorded.prior_fip').replace('{address}', '\u2068203.0.113.5\u2069')}`,
        );
        // The change stands: the title says so.
        expect(body().textContent).toContain(en('pub.danger.address.done.title'));
        expect(body().textContent).not.toContain(en('pub.danger.address.confirm.title').replace('{relay}', 'Family relay'));
        await openDetails();
        expect(tid('address-error-more')?.textContent).toBe(en('pub.rotate.not_recorded.l3'));
        expect(byAttr(body(), 'data-raw', 'true')?.textContent).toBe(raw);
        expect(done).toBe(1);
        // The move is made: no second press (it would reserve one more
        // address), and no question about a move that already happened.
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        expect(tid('address-consequence')).toBeNull();
        expect(btn('address-change-cancel')?.textContent).toBe(en('common.close'));
    });

    it('undone, and the new address could not be given back: that line stays in view (floor 7)', async () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: over_budget - fip-9902: The address was not changed. took 31s';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(
            en('pub.rotate.undone.leaked').replace('{id}', '\u2068fip-9902\u2069'),
        );
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        // Nothing moved: the confirm's count line is not drawn under
        // "Address not changed" (lead ruling B). The cost line was read
        // before the first press; the red line says the money now (L11).
        expect(tid('address-consequence')).toBeNull();
        expect(tid('address-cost')).toBeNull();
        await openDetails();
        expect(tid('address-error-more')?.textContent).toBe(en('pub.rotate.undone.over_budget'));
    });

    it('a move that did not finish: a result title, not the confirm question (lead ruling B)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 not_tried not_tried: The address move did not finish. Cause: x';
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(body().textContent).toContain(en('pub.danger.address.unfinished.title'));
        expect(body().textContent).not.toContain(en('pub.danger.address.confirm.title').replace('{relay}', 'Family relay'));
        expect(EN['pub.danger.address.unfinished.title'].split(/\s+/).length).toBeLessThanOrEqual(4);
        expect(tid('address-error')?.textContent).toBe(
            `${en('pub.rotate.not_recorded.unfinished')}\n${en('pub.rotate.not_recorded.prior_kept').replace('{address}', '\u2068203.0.113.5\u2069')}`,
        );
        // The sheet's own button is disabled here, so the line says the
        // one next step (floor 3, R4).
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        // The step names the button that works ("Close"), not the one
        // switched off (design 2 §2.3), and no pronoun points at a title
        // that names a change, not the address (OWN-4).
        expect(en('pub.rotate.not_recorded.unfinished')).toBe('Close and try again.');
        // A problem, so the lines stay red.
        expect(tid('address-error')?.style.color).toBe('var(--red)');
        await openDetails();
        expect(tid('address-error-more')?.textContent).toBe(en('pub.danger.address.done.body_held_more'));
    });

    it('a move that stands is a result: its lines in the ordinary colour, where to give the old address back under Details', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 written -: The address move stands. Cause: x';
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(body().textContent).toContain(en('pub.danger.address.done.title'));
        expect(tid('address-error')?.textContent).toBe(
            en('pub.rotate.not_recorded.prior_kept').replace('{address}', '\u2068203.0.113.5\u2069'),
        );
        expect(tid('address-error')?.style.color).toBe('var(--fg)');
        await openDetails();
        const more = all(body(), (x) => x.getAttribute?.('data-testid') === 'address-error-more').map((x) => x.textContent);
        expect(more).toEqual([en('pub.rotate.not_recorded.l3'), en('pub.rotate.not_recorded.told'), en('pub.danger.address.done.body_held_more')]);
    });

    it('a failure with no code, the press sent no address id: the sheet\'s own two lines (L2)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'hetzner: assign floating ip: 503 service unavailable';
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.rotate.undone.check'));
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(body().textContent).not.toContain(en('pub.fail.generic'));
        expect(tid('address-cost')).toBeNull();
        await openDetails();
        expect(tid('address-error-more')).toBeNull();
        expect(byAttr(body(), 'data-raw', 'true')?.textContent).toBe('hetzner: assign floating ip: 503 service unavailable');
        // The button is still the retry.
        expect(btn('address-change-go')?.getAttribute('disabled') ?? null).toBeNull();
    });

    it('a failure with no code after the person typed an address id: no money line, Daal rented nothing (L2, DA2-3)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'dial tcp 198.51.100.9:443: i/o timeout';
        };
        await mountFailing(() => {});
        await openSheet();
        await openDetails();
        const input = all(body(), (x) => x.nodeName === 'INPUT')[0];
        await rig.type(input, 'fip-555');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        // The title says it; no red line is left, and no money line.
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(tid('address-error')).toBeNull();
        // Daal rented nothing, so the line about money is not on the
        // failure. The cost line is not either: an id was typed, so the
        // press rents nothing, and this is a result (walk 2026-12-12).
        expect(tid('address-cost')).toBeNull();
        // "Daal could not reach the relay." is the cause, under Details.
        expect(tid('address-error-more')?.textContent).toBe(en('pub.fail.unreachable'));
    });

    it('undone because the server shows a different key: that sentence in view, why under Details (L9, DA2-1)', async () => {
        const raw = 'E_ADDRESS_MOVE_UNDONE: E_RELAY_KEYS_CHANGED - -: The address was not changed. E_RELAY_KEYS_CHANGED: reality key differs';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        await mountFailing(() => {});
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.relay_keys_changed'));
        // A retry cannot fix a changed key: the button that rents again
        // goes, and its cost line with it (ADDR-UNDONE-BUTTON, CT-R4).
        expect(btn('address-change-go')).toBeNull();
        expect(tid('address-cost')).toBeNull();
        expect(EN['pub.relay_keys_changed']).toBe('This server shows a different key. Rebuild it, then give people new files.');
        await openDetails();
        expect(tid('address-error-more')?.textContent).toBe(en('pub.relay_keys_changed.more'));
    });

    it('the row: title, one line, the one-word button at the end of the title line, named for a screen reader', async () => {
        await mountSwap();
        const b = btn('address-change')!;
        expect(b.textContent).toBe(en('pub.danger.address.action'));
        expect(b.getAttribute('aria-label')).toBe(en('pub.danger.address.title'));
    });

    it('an ordinary failure keeps the button, so the person can try again; the count line goes (lead ruling B)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_RELAY_UNREACHABLE: dial tcp: i/o timeout';
        };
        await mountFailing(() => {});
        await openSheet();
        expect(tid('address-consequence')).not.toBeNull();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(btn('address-change-go')?.getAttribute('disabled') ?? null).toBeNull();
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(tid('address-consequence')).toBeNull();
        await openDetails();
        expect(body().textContent).not.toContain(en('pub.danger.address.note_who'));
    });

    it('not changed, apps that would update by themselves: the download-address line is not drawn (lead ruling B)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_ADDRESS_MOVE_UNDONE: over_budget - -: The address was not changed. took 31s';
        };
        await rig.mount(
            <AddressSwap
                t={en}
                operatorId={1}
                relayLabel="Family relay"
                currentFloatingIpId="fip-1"
                canReserve
                mirrorsInPack={2}
                liveRecipients={3}
                now={() => NOW}
                runMgmt={async (fn, setErr, onRaw) => {
                    setErr(null);
                    try {
                        await fn();
                        return true;
                    } catch (e) {
                        onRaw?.(e);
                        setErr(String(e));
                        return false;
                    }
                }}
                onDone={() => {}}
            />,
        );
        await openSheet();
        expect(body().textContent).toContain(en('pub.danger.rotate_tls.confirm.body_fresh'));
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(body().textContent).not.toContain(en('pub.danger.rotate_tls.confirm.body_fresh'));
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
        // Raw text is under Details.
        expect(body().textContent).not.toContain('release: 409 conflict');
        await openDetails('address-done-details');
        const w = byAttr(body(), 'data-raw', 'true')!;
        expect(w.textContent).toBe('release: 409 conflict');
        expect(w.getAttribute('dir')).toBe('ltr');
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
        // That paragraph left the page in CALM-TEXT (pub.keep.what).
        expect(EN['pub.keep.what']).toBeUndefined();
    });

    it('the warnings title is plural-safe (S-20); neither result sheet has one (CALM-TEXT)', () => {
        expect(EN['pub.danger.address.done.warnings']).toBeUndefined();
        expect(EN['pub.danger.rebuild.done.warnings']).toBeUndefined();
    });
});

describe('the rebuild confirm does not promise repair without new files (S-3)', () => {
    it('its count line says each person needs a new file, on every path (CALM-TEXT: one line for both)', () => {
        expect(EN['pub.danger.rebuild.confirm.by_hand_fresh']).toBeUndefined();
        for (const k of ['pub.danger.rebuild.confirm.count', 'pub.danger.rebuild.confirm.count.one']) {
            expect(EN[k]).toMatch(/needs a new file/);
            expect(EN[k]).not.toMatch(/on their own|without handing files/);
        }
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
        await openDetails('address-done-details');
        expect(body().textContent).toContain(en('pub.danger.address.done.body_held_more'));
        expect(body().textContent).not.toContain(en('pub.danger.address.done.body'));
    });

    it('kept, and Daal could not list it: the warning is not drawn again (DA-4)', async () => {
        rotate = out({
            prior_address_kept: '198.51.100.40',
            warnings: ['the old address fip-40 was not released'],
            warning_codes: ['prior_address_not_released'],
            warning_reasons: ['fip-40'],
        });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        expect(tid('rotation-warning')).toBeNull();
        await openDetails('address-done-details');
        expect(byAttr(body(), 'data-raw', 'true')?.textContent).toBe('the old address fip-40 was not released');
    });

    it('an older app without the member: as before', async () => {
        rotate = out();
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        // People need a file, so where the old address went is in view,
        // and nothing is left for Details.
        expect(tid('address-done-first')?.textContent).toBe(en('pub.danger.address.done.body'));
        expect(btn('address-done-details')).toBeNull();
    });

    it('the confirm sheet line about the old address stays short (screen-text rule)', () => {
        expect(EN['pub.danger.address.confirm.old_ip'].split(/\s+/).length).toBeLessThanOrEqual(12);
        expect(EN['pub.danger.address.done.body_held'].split(/\s+/).length).toBeLessThanOrEqual(12);
    });
});

describe('the result names the step when people need a file (floor 4, RR-01)', () => {
    // No "New files for everyone" on this result: the move keeps the
    // relay's keys, so that flow would answer "already done" and hand out
    // the files made before the move, with the old address.
    it('a count of people: the per-person step under the count, Close alone', async () => {
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-note-behind')?.textContent).toBe(n('pub.danger.address.note_behind', 3));
        expect(tid('address-done-step')?.textContent).toBe(en('pub.danger.rotate_tls.done.step'));
        expect(btn('address-change-renew')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.renew.action'));
        expect(btn('address-change-close')).not.toBeNull();
    });

    it('"Up to {n}" when the counts are unknown: the step too', async () => {
        handlers.wizard_addons_list = () => {
            throw 'E_NOT_BUILT';
        };
        rotate = out({ note_outcome: 'written' });
        await mountSwap();
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('note_written');
        expect(tid('address-outcome')?.textContent).toBe(n('pub.danger.address.done.note_heal', 3));
        expect(tid('address-done-step')?.textContent).toBe(en('pub.danger.rotate_tls.done.step'));
        expect(btn('address-change-renew')).toBeNull();
    });

    it('only the file for everyone needs replacing: its own line, no per-person step', async () => {
        await mountSwap({ live: 0, everyoneFile: true });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.textContent).toBe(en('pub.danger.address.note_everyone'));
        expect(tid('address-done-step')).toBeNull();
        expect(btn('address-change-renew')).toBeNull();
    });

    it('nobody needs a file: no step, Close alone', async () => {
        await mountSwap({ live: 0 });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-done-step')).toBeNull();
        expect(btn('address-change-renew')).toBeNull();
        expect(btn('address-change-close')).not.toBeNull();
    });

    it('apps update by themselves: no step', async () => {
        handlers.wizard_freshness_status = () => ({ mirrors_in_pack: ['https://m.example/a'] });
        await mountSwap({ mirrorsInPack: 1, googleOnly: true });
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-outcome')?.getAttribute('data-case')).toBe('self_heal');
        expect(tid('address-done-step')).toBeNull();
    });
});

describe('the confirm sheet outside its fold (CR-8, PV-10)', () => {
    it('the current id typed under Details: why the button is off stays in view when the fold closes', async () => {
        await mountSwap({ fip: 'fip-1' });
        await openSheet();
        await openDetails();
        const input = all(body(), (x) => x.nodeName === 'INPUT')[0];
        await rig.type(input, 'fip-1');
        await rig.settle();
        expect(btn('address-change-go')?.getAttribute('disabled')).not.toBeNull();
        expect(body().textContent).toContain(en('pub.danger.address.field.fip_same'));
        await rig.click(btn('address-details'));
        await rig.settle();
        expect(btn('address-details')?.getAttribute('aria-expanded')).toBe('false');
        expect(body().textContent).toContain(en('pub.danger.address.field.fip_same'));
    });

    it('a coded refusal that rented nothing keeps the cost line before the button: its retry with the field empty rents (PV-10, review C-safety-7)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_RELAY_TOO_OLD: the relay cannot bind an address';
        };
        const { failureBlock } = await import('./failureText');
        await rig.mount(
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
                onDone={() => {}}
            />,
        );
        await openSheet();
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.rotate.too_old'));
        expect(body().textContent).toContain(en('pub.danger.address.failed.title'));
        expect(btn('address-change-go')?.getAttribute('disabled') ?? null).toBeNull();
        expect(tid('address-cost')?.textContent).toBe(en('pub.danger.address.confirm.cost'));
        // With an id typed the retry rents nothing: no cost line.
        await openDetails();
        await rig.type(all(body(), (x) => x.nodeName === 'INPUT')[0], 'fip-3');
        expect(tid('address-cost')).toBeNull();
    });
});

// Walk 2026-12-12 (C5): the red line under the address id stayed after
// the field was cleared, and the cost line showed where nothing is rented.
describe('wave 8: the address id field and the cost line', () => {
    async function mountReal() {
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
                onDone={() => {}}
            />,
        );
    }
    const idInput = () => all(body(), (x) => x.nodeName === 'INPUT')[0];

    it('a kept-address refusal goes once the field changes', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_ADDRESS_IS_KEPT: that address is an old one this relay still keeps; nothing was changed';
        };
        await mountReal();
        await openSheet();
        await openDetails();
        await rig.type(idInput(), 'fip-old');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.danger.address.field.fip_kept'));
        // Cleared: the line is about an id no longer there.
        await rig.type(idInput(), '');
        expect(tid('address-error')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.danger.address.field.fip_kept'));
        expect(body().textContent).toContain(en('pub.danger.address.confirm.title').replace('{relay}', 'Family relay'));
    });

    it('the wizard refusing the address the relay is on reads as the field line, and goes with the field', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'this relay is already on floating IP fip-9; re-attaching it would change nothing a censor can see. Leave the field empty to reserve a NEW address, or supply a different id';
        };
        await mountReal();
        await openSheet();
        await openDetails();
        await rig.type(idInput(), 'fip-9');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.danger.address.field.fip_same'));
        await rig.type(idInput(), 'fip-10');
        expect(tid('address-error')).toBeNull();
    });

    it('a standby refusal reads as the field line and goes with the field', async () => {
        const { fieldFailure, failureSaysMoney } = await import('./AddressSwap');
        const raw = "E_ADDRESS_IS_STANDBY: that address is this relay's standby; nothing was changed";
        expect(fieldFailure(raw)).toBe(true);
        expect(failureSaysMoney(raw, false)).toBe(false);
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        await mountReal();
        await openSheet();
        await openDetails();
        await rig.type(idInput(), 'fip-sb');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        expect(tid('address-error')?.textContent).toBe(en('pub.danger.address.field.fip_standby'));
        // Never the money line that told the owner to delete the standby.
        const leaked = en('pub.rotate.undone.leaked').split('{')[0];
        expect(body().textContent).not.toContain(leaked);
        await rig.type(idInput(), '');
        expect(tid('address-error')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.danger.address.field.fip_standby'));
    });

    it('another failure stays when the field changes', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_RELAY_TOO_OLD: the relay cannot bind an address';
        };
        await mountReal();
        await openSheet();
        await openDetails();
        await rig.type(idInput(), 'fip-3');
        await rig.click(btn('address-change-go'));
        await rig.settle();
        await rig.type(idInput(), '');
        expect(tid('address-error')?.textContent).toBe(en('pub.rotate.too_old'));
    });

    it('the cost line only while the press rents an address', async () => {
        await mountReal();
        await openSheet();
        expect(tid('address-cost')?.textContent).toBe(en('pub.danger.address.confirm.cost'));
        await openDetails();
        await rig.type(idInput(), '12345678');
        expect(tid('address-cost')).toBeNull();
        await rig.type(idInput(), '  ');
        expect(tid('address-cost')?.textContent).toBe(en('pub.danger.address.confirm.cost'));
    });
});
