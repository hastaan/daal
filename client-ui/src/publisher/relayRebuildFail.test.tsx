// A rebuild that failed after its update went out stands (R9, R2): the
// page re-reads the relay, the sheet says what stands, and it offers no
// second press. Driven through the real command wrappers against a fake
// shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr, byText } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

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
beforeEach(() => {
    calls.length = 0;
    handlers = {};
});

const { translate } = await import('../lib/i18n');
const { RelayRebuild } = await import('./RelayRebuild');
const { failureBlock } = await import('./failureText');
const en = (k: string) => translate('en', k);
const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (id: string) => byAttr(body(), 'data-button', id);
const disabled = (n: FakeNode | null) => n?.getAttribute('disabled') != null;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
/** Text outside every closed "Details": what the person sees. */
function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}
/** The sheet's one fold, by its summary's data-button: closed, and
 *  labelled "Details". */
function fold(id: string): FakeNode {
    const summary = btn(id);
    expect(summary, id).not.toBeNull();
    expect(summary!.textContent).toBe(en('ui.details'));
    const details = summary!.parentNode!;
    expect(details.nodeName).toBe('DETAILS');
    expect(details.getAttribute('open')).toBeNull();
    return details;
}

async function mount(
    onDone: () => void,
    extra: { everyoneFile?: boolean; onRenew?: () => void; mirrorsInPack?: number; liveRecipients?: number } = {},
) {
    return rig.mount(
        <RelayRebuild
            t={en}
            operatorId={1}
            relayLabel="Family relay"
            confirmPhrase="family"
            provider="hetzner"
            currentRegion="fsn1"
            serverType="cx22"
            currentProfile="iran-default"
            servedFamilies={['vless-reality', 'websocket-tls', 'naive', 'hysteria2']}
            mirrorsInPack={extra.mirrorsInPack ?? 0}
            liveRecipients={extra.liveRecipients ?? 3}
            everyoneFile={extra.everyoneFile}
            onRenew={extra.onRenew}
            // The page's runMgmt: the raw error to onRaw, then the
            // explanation and the raw words in one block.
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

/** Open L6, pick the narrower profile, continue. */
async function toConfirmL6() {
    // Three rows' buttons are one word now ("Change", "Move"): by id.
    await rig.click(btn('rebuild-profile'));
    await rig.click(byAttr(body(), 'data-option', 'iran-tcp443'));
    await rig.click(byText(body(), en('pub.danger.rebuild.confirm.next')));
}

/** …then type the name and press go. */
async function runL6() {
    await toConfirmL6();
    const inputs = all(body(), (n) => n.nodeName === 'INPUT');
    // The name field is the first; the optional reason is under Details.
    await rig.type(inputs[0], 'family');
    expect(disabled(btn('rebuild-go'))).toBe(false);
    await rig.click(btn('rebuild-go'));
    await rig.settle();
}

describe('a rebuild that fails', () => {
    it('stands but was not recorded: the page re-reads, every file must be renewed, no second press', async () => {
        const raw = 'E_ROTATION_NOT_RECORDED: L6 - -: The relay was changed and its update was published. Cause: db';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mount(() => done++);
        await runL6();
        expect(calls.filter((c) => c === 'wizard_rotate_execute')).toHaveLength(1);
        expect(done).toBe(1);
        // CALM-TEXT H6: the sheet says what is true now; the one line
        // in view, the history line and the raw text under Details.
        expect(body().textContent).toContain(en('pub.danger.rebuild.done.title'));
        expect(tid('rebuild-error')?.textContent).toBe(en('pub.renew.after_rebuild'));
        expect(tid('rebuild-count')).toBeNull();
        const details = fold('rebuild-details');
        // CALM-TEXT 2: the history line is a sentence of the app, drawn as
        // one above the raw block, not inside it.
        expect(tid('rebuild-stands-more')?.textContent).toBe(en('pub.rotate.not_recorded.other'));
        expect(all(details, (n) => n.getAttribute?.('data-raw') === 'true').map((n) => n.textContent)).toEqual([raw]);
        expect(visible(body())).not.toContain(raw);
        // Not a failed press: the rebuild stands (L1), so no "may be deleted".
        expect(tid('rebuild-failed')).toBeNull();
        // The old server is gone: no second press, and Back cannot lead
        // to another choice.
        expect(disabled(btn('rebuild-go'))).toBe(true);
        expect(btn('rebuild-back')?.textContent).toBe(en('common.close'));
        // No download address: no step for it.
        expect(tid('rebuild-stands-fresh')).toBeNull();
    });

    it('stands: the button that starts giving files and the download-address step, as on the done sheet (PV-16)', async () => {
        handlers.wizard_rotate_execute = () => {
            throw 'E_ROTATION_NOT_RECORDED: L6 - -: The relay was changed and its update was published. Cause: db';
        };
        let renew = 0;
        await mount(() => {}, { onRenew: () => renew++, mirrorsInPack: 1 });
        await runL6();
        expect(tid('rebuild-error')?.textContent).toBe(en('pub.renew.after_rebuild'));
        expect(tid('rebuild-stands-fresh')?.textContent).toBe(en('pub.renew.after_rebuild.fresh'));
        expect(visible(body())).toContain(en('pub.renew.after_rebuild.fresh'));
        // Never a second press: the rebuild button is gone, not live.
        expect(btn('rebuild-go')).toBeNull();
        expect(btn('rebuild-stands-renew')?.textContent).toBe(en('pub.renew.action'));
        await rig.click(btn('rebuild-stands-renew'));
        expect(renew).toBe(1);
        expect(calls.filter((c) => c === 'wizard_rotate_execute')).toHaveLength(1);
    });

    it('an ordinary failure: the page is not told the relay changed, and the button stays', async () => {
        const raw = 'E_RELAY_UNREACHABLE: dial tcp: i/o timeout';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mount(() => done++);
        await runL6();
        expect(done).toBe(0);
        // CALM-TEXT 2 (L2, DR2-1, OE2-02): the sheet's own line in view,
        // red; "This cannot be undone." in its short form; the code's
        // sentence under Details above the raw text.
        expect(tid('rebuild-failed')?.textContent).toBe(en('pub.danger.rebuild.failed'));
        expect(tid('rebuild-failed')?.style.color).toBe('var(--red)');
        const shownAll = visible(body());
        expect(tid('rebuild-no-undo')?.textContent).toBe(en('pub.danger.rebuild.confirm.no_undo_short'));
        expect(shownAll).not.toContain(en('pub.danger.rebuild.confirm.no_undo'));
        expect(shownAll).not.toContain(en('pub.fail.unreachable'));
        expect(tid('rebuild-error')?.textContent).toBe(en('pub.fail.unreachable'));
        const det = fold('rebuild-details');
        expect(det.textContent).toContain(en('pub.fail.unreachable'));
        expect(det.textContent).toContain(raw);
        expect(det.textContent!.indexOf(en('pub.fail.unreachable'))).toBeLessThan(det.textContent!.indexOf(raw));
        expect(visible(body())).not.toContain(raw);
        expect(disabled(btn('rebuild-go'))).toBe(false);
        expect(btn('rebuild-back')?.textContent).toBe(en('pub.danger.rebuild.confirm.back'));
    });

    it('a locked Daal: the whole sentence stays in view under the sheet\'s own line (RR-04, floor 3, ruling C, CT-R5)', async () => {
        const raw = 'E_CUSTODY_LOCKED: keystore is locked';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mount(() => done++);
        await runL6();
        expect(done).toBe(0);
        expect(tid('rebuild-failed')?.textContent).toBe(en('pub.danger.rebuild.failed'));
        const shown = visible(body());
        // The line above ("The old server may be deleted.") does not say
        // that Daal is locked, so the step comes with its reason (L5,
        // ruling C as written): never the step alone.
        // (LOCKED-ONE-FORM: the address sheet's step now reads the same
        // whole sentence, so "the step alone" cannot appear anywhere.)
        const step = en('pub.fail.locked');
        expect(shown).toContain(step);
        expect(en('pub.rotate.next.e_custody_locked')).toBe(step);
        // Drawn once, in view and red, after the sheet's own line.
        const errs = all(body(), (n) => n.getAttribute?.('data-testid') === 'rebuild-error');
        expect(errs).toHaveLength(1);
        expect(errs[0].textContent).toBe(step);
        expect(errs[0].style.color).toBe('var(--red)');
        expect(shown.indexOf(en('pub.danger.rebuild.failed'))).toBeLessThan(shown.indexOf(step));
        const det = fold('rebuild-details');
        expect(det.textContent).not.toContain(en('pub.fail.locked'));
        expect(det.textContent).toContain(raw);
        expect(shown).not.toContain(raw);
    });

    it('a failure with no code: only the sheet\'s own line in view, no general sentence; raw under Details', async () => {
        const raw = 'server create failed: timed out';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        await mount(() => {});
        await runL6();
        expect(tid('rebuild-failed')?.textContent).toBe(en('pub.danger.rebuild.failed'));
        expect(tid('rebuild-error')).toBeNull();
        const shown = visible(body());
        expect(shown).not.toContain(en('pub.fail.generic'));
        expect(shown).not.toContain(en('pub.fail.unreachable'));
        expect(fold('rebuild-details').textContent).toContain(raw);
        expect(shown).not.toContain(raw);
        expect(disabled(btn('rebuild-go'))).toBe(false);
    });

    it('a relay too old: the sheet\'s own line, not "Nothing was changed." (may be false after the delete)', async () => {
        const raw = 'E_RELAY_TOO_OLD: no such verb';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        await mount(() => {});
        await runL6();
        expect(tid('rebuild-failed')?.textContent).toBe(en('pub.danger.rebuild.failed'));
        expect(tid('rebuild-error')).toBeNull();
        expect(fold('rebuild-details').textContent).toContain(raw);
    });
});

describe('the rebuild sheets say less (CALM-TEXT)', () => {
    it('step 1 of the ways names each choice by its ways, not by a slug', async () => {
        await mount(() => {});
        await rig.click(btn('rebuild-profile'));
        const row = byAttr(body(), 'data-option', 'iran-tcp443')!;
        expect(row.textContent).toBe(['VLESS Reality', 'WebSocket TLS', 'Naive'].join(', '));
        expect(visible(body())).not.toContain('iran-tcp443');
        // The current choice says so (CALM-TEXT 2, OW-25).
        expect(byAttr(body(), 'data-option', 'iran-default')!.textContent).toContain(en('network.in_use'));
        expect(row.textContent).not.toContain(en('network.in_use'));
        await rig.click(row);
        expect(visible(body())).toContain(en('pub.danger.rebuild.profile.drops').replace('{families}', 'Hysteria 2'));
    });

    it('the confirm: the count and "cannot be undone" in view (floor 1, 2); the rest under one closed Details', async () => {
        await mount(() => {});
        await toConfirmL6();
        const shown = visible(body());
        expect(tid('rebuild-count')?.textContent).toBe(en('pub.danger.rebuild.confirm.count').replace('{count}', '3'));
        expect(shown).toContain(en('pub.danger.rebuild.confirm.count').replace('{count}', '3'));
        expect(shown).toContain(en('pub.danger.rebuild.confirm.no_undo'));
        expect(shown).toContain(en('pub.danger.rebuild.type_name'));
        const details = fold('rebuild-details');
        expect(details.textContent).toContain(en('pub.danger.rebuild.confirm.half_way'));
        expect(details.textContent).toContain(en('pub.danger.rebuild.confirm.reason'));
        expect(shown).not.toContain(en('pub.danger.rebuild.confirm.half_way'));
        expect(shown).not.toContain(en('pub.danger.rebuild.confirm.reason'));
        // The optional field is in the fold; the name field is not.
        expect(all(details, (n) => n.nodeName === 'INPUT')).toHaveLength(1);
        expect(details.textContent).toContain(en('pub.danger.rebuild.confirm.downtime'));
        expect(details.textContent).not.toContain('~3min');
        // No file for everyone: no sentence about it.
        expect(tid('rebuild-everyone')).toBeNull();
    });

    it('the confirm with a file for everyone: the count line covers it; with nobody on the list the fixed sentence follows (floor 1, EF, OE2-02)', async () => {
        await mount(() => {}, { everyoneFile: true });
        await toConfirmL6();
        expect(visible(tid('rebuild-count')!)).toBe(en('pub.danger.rebuild.confirm.count').replace('{count}', '3'));
        expect(en('pub.danger.rebuild.confirm.count')).toContain('Everyone needs a new file.');
        expect(tid('rebuild-everyone')).toBeNull();
        await rig.unmountAll();
        await mount(() => {}, { everyoneFile: true, liveRecipients: 0 });
        await toConfirmL6();
        expect(visible(tid('rebuild-count')!)).toBe(
            `${en('pub.danger.rebuild.confirm.count_none')} ${en('pub.danger.address.note_everyone')}`,
        );
    });

    it('the rows: the heading once, one-word buttons named by their row, no line per row', async () => {
        await mount(() => {});
        expect(all(body(), (n) => n.getAttribute?.('data-testid') === 'rebuild-heading')).toHaveLength(1);
        expect(visible(tid('rebuild-heading')!)).toBe(en('pub.danger.rebuild.heading'));
        expect(btn('rebuild-region')?.getAttribute('aria-label')).toBe(en('pub.danger.rebuild.region.title'));
        expect(btn('rebuild-provider')?.getAttribute('aria-label')).toBe(en('pub.danger.rebuild.provider.title'));
        expect(btn('rebuild-profile')?.getAttribute('aria-label')).toBe(en('pub.danger.rebuild.profile.title'));
        expect(visible(body()).split(en('pub.danger.rebuild.heading').replace(/\.$/, '')).length - 1).toBe(1);
    });

    it('hosting company step: no fragment for a company with nothing to choose by, never a raw key', async () => {
        await mount(() => {});
        await rig.click(btn('rebuild-provider'));
        expect(visible(body())).not.toContain('pub.danger.rebuild.provider.where.');
    });

    it('the result: one line in view and the renew button; a paid address in view, the rest under Details', async () => {
        handlers.wizard_rotate_execute = () => ({
            summary: 'ok',
            warnings: ['fip kept', 'something raw'],
            warning_codes: ['fip_other_provider', ''],
            warning_reasons: ['fip-77', ''],
        });
        let renew = 0;
        await rig.mount(
            <RelayRebuild
                t={en}
                operatorId={1}
                relayLabel="Family relay"
                confirmPhrase="family"
                provider="hetzner"
                currentRegion="fsn1"
                serverType="cx22"
                currentProfile="iran-default"
                servedFamilies={['vless-reality', 'websocket-tls', 'naive', 'hysteria2']}
                mirrorsInPack={1}
                liveRecipients={3}
                runMgmt={async (fn) => {
                    await fn();
                    return true;
                }}
                onDone={() => {}}
                onRenew={() => renew++}
            />,
        );
        await runL6();
        const shown = visible(body());
        expect(tid('rebuild-done-line')?.textContent).toBe(en('pub.renew.after_rebuild'));
        expect(byText(body(), en('pub.renew.action'))).not.toBeNull();
        // Floor 7: the address that still costs money stays in view.
        expect(tid('rotation-warning')?.getAttribute('data-code')).toBe('fip_other_provider');
        expect(shown).not.toContain('something raw');
        const details = fold('rebuild-done-details');
        // CALM-TEXT 2 (L12, R6): the download-address step is in view.
        expect(tid('rebuild-done-fresh')?.textContent).toBe(en('pub.renew.after_rebuild.fresh'));
        expect(details.textContent).not.toContain(en('pub.renew.after_rebuild.fresh'));
        expect(details.textContent).toContain('something raw');
        await rig.click(byText(body(), en('pub.renew.action')));
        expect(renew).toBe(1);
    });

    it('the result on a relay that updates through Google alone: no download-address step (DR2-2)', async () => {
        handlers.wizard_rotate_execute = () => ({ summary: 'ok', warnings: [], warning_codes: [], warning_reasons: [] });
        await rig.mount(
            <RelayRebuild
                t={en}
                operatorId={1}
                relayLabel="Family relay"
                confirmPhrase="family"
                provider="hetzner"
                currentRegion="fsn1"
                serverType="cx22"
                currentProfile="iran-default"
                servedFamilies={['vless-reality', 'websocket-tls', 'naive', 'hysteria2']}
                mirrorsInPack={1}
                googleOnly
                liveRecipients={3}
                runMgmt={async (fn) => {
                    await fn();
                    return true;
                }}
                onDone={() => {}}
            />,
        );
        await runL6();
        expect(tid('rebuild-done-line')?.textContent).toBe(en('pub.renew.after_rebuild'));
        expect(tid('rebuild-done-fresh')).toBeNull();
        expect(body().textContent).not.toContain(en('pub.renew.after_rebuild.fresh'));
    });
});
