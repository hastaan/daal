// CALM-TEXT, publisher setup: every fold this pass added or joined is
// closed by default and opens, and every safety-floor line the design
// keeps is on the screen without opening anything
// (build/finish/calm-text/design-publisher-setup.md).
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import uiEn from '../i18n/en.json';
import uiFa from '../i18n/fa.json';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        const h = handlers[cmd];
        if (!h) throw `E_NOT_BUILT: ${cmd} is not mocked`;
        return h(args);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const EN = { ...(uiEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? `MISSING:${k}`;
const btn = (c: FakeNode, name: string) => byAttr(c, 'data-button', name);
const tid = (c: FakeNode, id: string) => byAttr(c, 'data-testid', id);
const text = (n: FakeNode | null | undefined) => n?.textContent ?? '';
/** The <details> folds (WhatIsThis) under a node. */
const details = (c: FakeNode) => all(c, (n) => n.nodeName === 'DETAILS');

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
beforeEach(() => {
    handlers = {};
});
afterEach(async () => {
    await rig.unmountAll();
});

describe('the wizard', () => {
    it('key step: the cost line (floor 2), two numbered steps, no line under an empty key field', async () => {
        handlers = {
            wizard_hosting_account_status: () => ({ hetzner: { connected: false, account: false }, vultr: { connected: false, account: false } }),
            wizard_saved_cloud_token: () => null,
            wizard_addon_cdn_account: () => ({ connected: false, zone: '' }),
            wizard_google_account: () => ({ connected: false, script_made: false, url: '', sign_in: false }),
        };
        const { default: PublisherWizard } = await import('./PublisherWizard');
        const m = await rig.mount(<PublisherWizard t={t} onDone={() => {}} onCancel={() => {}} />);
        // The host list has no intro line.
        expect(text(m.container)).not.toContain('Daal rents');
        await rig.click(btn(m.container, 'wiz-next'));
        expect(text(tid(m.container, 'wizard-cost'))).toBe(EN['wiz.step.cloud.line']);
        expect(all(tid(m.container, 'wizard-guide')!, (n) => n.nodeName === 'LI')).toHaveLength(2);
        // OE2-13: step 1 is the sign-up link alone.
        expect(text(m.container)).not.toContain('Make a Hetzner account');
        expect(btn(m.container, 'hetzner-signup')).toBeTruthy();
        expect(text(m.container)).not.toContain(EN['wiz.provider.token.stored']);
    });

    it('the relay wait is data; the sentence that it does not answer is said once (OE2-14)', () => {
        expect(EN['wiz.build.wait.line']).toBe('Try {n} of {max} · {time}');
        expect(EN['wiz.build.wait.line']).not.toMatch(/relay/i);
        // Persian: a middle dot beside Persian digits reads as a zero
        // («۶۰ · ۰:۰۰»), so the line takes the Persian comma (FT walk h).
        const fa = (uiFa as Record<string, string>)['wiz.build.wait.line'];
        expect(fa).toBe('تلاش {n} از {max}، {time}');
        expect(fa).not.toContain('·');
    });

    it('leaving a setup has three names: "Cancel setup", "Delete the server", "Remove from Daal" (OE2-11)', async () => {
        expect(EN['wiz.cancel']).toBe('Cancel setup');
        expect(EN['pub.more.remove_setup']).toBe('Cancel setup');
        for (const k of [
            'wiz.build.cancel.go',
            'pub.setup.cancel.delete',
            'pub.setup.cancel.delete_mine',
            'pub.setup.recover.btn.delete_server',
            'pub.setup.recover.btn.delete_and_stop',
        ]) {
            expect(EN[k], k).toBe('Delete the server');
        }
        for (const k of ['wiz.cancel.go', 'wiz.build.cancelled.remove']) expect(EN[k], k).toBe('Remove from Daal');
        // Where no server is known to be there, the button says what it deletes.
        const { buttonKey, cancelDeleteKey, recoveryFixture } = await import('./setupRecovery');
        expect(buttonKey('delete_server', 'server_running')).toBe('pub.setup.recover.btn.delete_server');
        expect(buttonKey('delete_server', 'nothing_billing')).toBe('pub.setup.recover.btn.delete_whatever');
        expect(cancelDeleteKey(recoveryFixture('server_running'), 'delete')).toBe('pub.setup.cancel.delete');
        expect(cancelDeleteKey(recoveryFixture('unknown'), 'delete')).toBe('pub.setup.recover.btn.delete_whatever');
        expect(cancelDeleteKey(recoveryFixture('nothing_billing', { billing: 'yes' }), 'delete')).toBe(
            'pub.setup.recover.btn.delete_whatever',
        );
        expect(cancelDeleteKey(recoveryFixture('server_running', { server_origin: 'yours' }), 'yours_choice')).toBe(
            'pub.setup.cancel.delete_mine',
        );
    });

    it('a failed command is one plain line; the raw text waits under "Details", closed', async () => {
        const raw = 'hcloud: POST /v1/servers: context deadline exceeded (Client.Timeout)';
        (globalThis as unknown as { window: Record<string, unknown> }).window.__TAURI_INTERNALS__ = {};
        try {
            handlers = {
                wizard_hosting_account_status: () => ({ hetzner: { connected: false, account: false }, vultr: { connected: false, account: false } }),
                wizard_saved_cloud_token: () => null,
                wizard_addon_cdn_account: () => ({ connected: false, zone: '' }),
                wizard_google_account: () => ({ connected: false, script_made: false, url: '', sign_in: false }),
                wizard_store_cloud_token: () => {
                    throw raw;
                },
            };
            const { default: PublisherWizard } = await import('./PublisherWizard');
            const m = await rig.mount(<PublisherWizard t={t} onDone={() => {}} onCancel={() => {}} />);
            await rig.click(btn(m.container, 'wiz-next'));
            await rig.type(all(m.container, (n) => n.nodeName === 'INPUT')[0], 'hcloud-key');
            await rig.click(btn(m.container, 'wiz-next'));
            for (let i = 0; i < 40 && !tid(m.container, 'wizard-error'); i++) await rig.settle(1);
            const box = tid(m.container, 'wizard-error')!;
            expect(text(box)).toContain(EN['pub.fail.unreachable']);
            expect(text(box)).not.toContain('deadline');
            const fold = btn(box, 'wizard-error-details')!;
            expect(text(fold)).toContain(EN['ui.details']);
            expect(fold.getAttribute('aria-expanded')).toBe('false');
            await rig.click(fold);
            expect(text(box)).toContain(raw);
        } finally {
            delete (globalThis as unknown as { window: Record<string, unknown> }).window.__TAURI_INTERNALS__;
        }
    });
});

describe('the backup page', () => {
    it('the paper warning is visible (floor 7); why and what is in it wait under "Details"', async () => {
        const { BackupReady } = await import('./BackupPage');
        const { backupStatusFixture } = await import('./backup');
        const m = await rig.mount(
            <BackupReady t={t} status={backupStatusFixture()} busy={false} savedWords={false} onCreateWords={() => {}} onMake={() => {}} />,
        );
        expect(text(tid(m.container, 'backup-warning'))).toBe(EN['pub.backup.warning']);
        const fold = btn(m.container, 'backup-contents')!;
        expect(text(fold)).toBe(EN['ui.details']);
        expect(fold.getAttribute('aria-expanded')).toBe('false');
        expect(text(m.container)).not.toContain(EN['pub.backup.warning.why']);
        await rig.click(fold);
        expect(text(m.container)).toContain(EN['pub.backup.warning.why']);
        expect(text(m.container)).toContain('The backup will have:');
    });
});

describe('the restore notice', () => {
    it('title, the old-phone line (floor 7) and "Change access key" are visible; the rest is under "Details"', async () => {
        const { RestoreNoticeCard } = await import('./RestoreNotice');
        const { restoreNoticeFixture } = await import('./backup');
        const m = await rig.mount(<RestoreNoticeCard t={t} notice={restoreNoticeFixture()} onEnterKey={() => {}} onDismiss={() => {}} />);
        expect(text(m.container)).toContain(EN['pub.restore.oldphone.title']);
        expect(text(m.container)).toContain(EN['pub.restore.warn.line']);
        expect(text(btn(m.container, 'new-key'))).toBe(EN['pub.restore.oldphone.newkey']);
        const fold = btn(m.container, 'restore-what')!;
        expect(text(fold)).toBe(EN['ui.details']);
        expect(fold.getAttribute('aria-expanded')).toBe('false');
        expect(text(m.container)).not.toContain(EN['pub.restore.oldphone.body3']);
        await rig.click(fold);
        expect(text(m.container)).toContain(EN['pub.restore.oldphone.body3']);
    });

    it('"OK" sits below the fold and below "Change access key" (L12, R7)', async () => {
        const { RestoreNoticeCard } = await import('./RestoreNotice');
        const { restoreNoticeFixture } = await import('./backup');
        const m = await rig.mount(<RestoreNoticeCard t={t} notice={restoreNoticeFixture()} onEnterKey={() => {}} onDismiss={() => {}} />);
        const order = all(m.container, (n) => n.nodeType === 1 && ['restore-what', 'new-key', 'understand'].includes(n.getAttribute('data-button') ?? ''))
            .map((n) => n.getAttribute('data-button'));
        expect(order).toEqual(['restore-what', 'new-key', 'understand']);
        // Floor 7, PS-1: the old phone can still make files people trust.
        expect(EN['pub.restore.warn.line']).toContain('make files your people trust');
    });

    it('the key sheet: one "Details" for every raw text, closed', async () => {
        const { NewHostingKeySheet } = await import('./RestoreNotice');
        const { restoreNoticeFixture } = await import('./backup');
        const notice = restoreNoticeFixture({
            relays: [
                { ...restoreNoticeFixture().relays[0], id: 1, nickname: 'A' },
                { ...restoreNoticeFixture().relays[0], id: 4, nickname: 'V', provider: 'vultr' },
            ],
        });
        const deps = {
            replaceKey: async (p: string, _t: string, ids: number[]) => {
                if (p === 'vultr') throw 'E_HOSTING_KEY_REJECTED: 401 from vultr';
                return ids;
            },
            check: async () => {
                throw 'E_RELAY_UNREACHABLE: relay 1 timed out';
            },
        };
        const m = await rig.mount(<NewHostingKeySheet t={t} notice={notice} onClose={() => {}} deps={deps} />);
        // Floor 7: the step only the person can do, visible.
        expect(text(m.container)).toContain(EN['pub.restore.newkey.body']);
        expect(text(m.container)).toContain('Hetzner');
        const fields = all(m.container, (n) => n.nodeName === 'INPUT');
        await rig.type(fields[0], 'new-hetzner');
        await rig.type(fields[1], 'new-vultr');
        await rig.click(btn(m.container, 'save-key'));
        expect(text(tid(m.container, 'key-refused'))).toBe(EN['pub.restore.newkey.rejected']);
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(text(folds[0])).toContain('401 from vultr');
        expect(text(folds[0])).toContain('relay 1 timed out');
    });
});

describe('the setup recovery card', () => {
    it('could not check: the money line is visible (floor 2); the failure, the warnings and the raw lines share one closed "Details"', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const rec = { ...recoveryFixture('unknown'), details: ['account: GET /servers 503'] };
        const m = await rig.mount(
            <SetupRecoveryCard
                t={t}
                rec={rec}
                busy={false}
                error={{ message: EN['pub.fail.generic'], detail: 'E_SOMETHING: boom' }}
                outcome={{
                    server_deleted: false,
                    ssh_key_deleted: false,
                    firewall_deleted: false,
                    local_removed: false,
                    warnings: ['firewall 9 not found'],
                    addresses: [],
                    retry_needed: false,
                }}
                onButton={() => {}}
            />,
        );
        expect(text(m.container)).toContain(EN['pub.setup.recover.unknown']);
        expect(text(m.container)).toContain(EN['pub.setup.recover.deleted.server_kept']);
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(text(folds[0])).toContain(EN['ui.details']);
        const inside = text(folds[0]);
        // Why it could not check is the fold's first line, not a visible one.
        expect(inside.indexOf(EN['pub.setup.recover.why.offline'])).toBeGreaterThanOrEqual(0);
        expect(inside.indexOf(EN['pub.setup.recover.why.offline'])).toBeLessThan(inside.indexOf('E_SOMETHING: boom'));
        expect(inside.indexOf('E_SOMETHING: boom')).toBeLessThan(inside.indexOf('firewall 9 not found'));
        expect(inside.indexOf('firewall 9 not found')).toBeLessThan(inside.indexOf('GET /servers 503'));
        // The check failed, so its button repeats it: "Try again".
        expect(text(btn(m.container, 'check_again'))).toBe(EN['wiz.build.retry']);
    });

    it('could not check because Daal is locked: the step stays in view (L5)', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const m = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('unknown', { check_error: 'custody_locked' })} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        expect(text(m.container)).toContain(EN['pub.setup.recover.why.custody_locked']);
        expect(details(m.container)).toHaveLength(0);
    });

    it('could not check, and no retry can fix it (no key, account refused): the cause stays in view (PV-06)', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture, checkErrorFoldKey, recoveryView } = await import('./setupRecovery');
        for (const c of ['no_token', 'account_unreadable'] as const) {
            const rec = recoveryFixture('unknown', { check_error: c, details: [] });
            const m = await rig.mount(
                <SetupRecoveryCard t={t} rec={rec} busy={false} error={null} outcome={null} onButton={() => {}} />,
            );
            expect(text(m.container), c).toContain(EN[`pub.setup.recover.why.${c}`]);
            expect(details(m.container), c).toHaveLength(0);
            expect(checkErrorFoldKey(rec), c).toBeNull();
        }
        // Only the causes a retry may fix go in the fold.
        for (const c of ['offline', 'failed'] as const) {
            const rec = recoveryFixture('unknown', { check_error: c });
            expect(recoveryView(rec).bodyKeys, c).toEqual([]);
            expect(checkErrorFoldKey(rec), c).toBe(`pub.setup.recover.why.${c}`);
        }
    });

    it('a running server: the sentence has no data; the address and date are in Details; the chip has its own line (OE2-17)', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const m = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('server_running')} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        expect(EN['pub.setup.recover.server_running']).toBe('A server is running and costs money.');
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(text(folds[0])).toContain('203.0.113.7');
        expect(text(tid(m.container, 'details-lead'))).toContain('203.0.113.7');
        // The row names the server; the chip is a block of its own.
        const li = all(m.container, (n) => n.nodeName === 'LI')[0];
        expect(text(li)).toContain('daal-fsn1-0011223344556677');
        const chip = all(li, (n) => n.nodeType === 1 && text(n) === EN['pub.account.billing.yes'])[0];
        expect(chip.style.display).toBe('block');
        // No date in the journal: no dangling "started".
        const noDate = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('server_running', { started_at_unix: 0 })} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        expect(text(noDate.container)).not.toContain('started');
        expect(text(noDate.container)).not.toContain('{date}');
    });

    it('a setup still running: the same button says "Check again" (nothing failed)', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const m = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('running')} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        expect(text(btn(m.container, 'check_again'))).toBe(EN['pub.setup.recover.btn.check_again']);
    });

    it('the person\'s own server: the money line is in view (floor 2, L12 R2)', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const m = await rig.mount(
            <SetupRecoveryCard
                t={t}
                rec={recoveryFixture('server_running', { server_origin: 'yours' })}
                busy={false}
                error={null}
                outcome={null}
                onButton={() => {}}
            />,
        );
        expect(text(m.container)).toContain(EN['pub.setup.cancel.keep_mine.line']);
        expect(EN['pub.setup.cancel.keep_mine.line']).toMatch(/costs money/);
    });

    it('"Delete for good?": with a list no sentence about what goes; with no list the line says what is touched; always "cannot be undone"', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const { recoveryFixture } = await import('./setupRecovery');
        const withList = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('server_running')} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        await rig.click(btn(withList.container, 'delete_server'));
        let body = text(withList.container);
        expect(body).toContain(EN['pub.setup.recover.confirm.final']);
        expect(body).toContain('daal-fsn1-0011223344556677');
        expect(body).not.toContain(EN['pub.setup.recover.confirm.delete_whatever']);
        await rig.unmountAll();
        const noList = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('unknown')} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        await rig.click(btn(noList.container, 'delete_whatever'));
        body = text(noList.container);
        expect(body).toContain(EN['pub.setup.recover.confirm.delete_whatever']);
        expect(body).toContain(EN['pub.setup.recover.confirm.final']);
        await rig.unmountAll();
        const rebuild = await rig.mount(
            <SetupRecoveryCard
                t={t}
                rec={recoveryFixture('server_running', { provider: 'vultr', can_finish_here: false })}
                busy={false}
                error={null}
                outcome={null}
                onButton={() => {}}
            />,
        );
        await rig.click(btn(rebuild.container, 'delete_and_rebuild'));
        // Floor 2: renting again costs money.
        expect(text(rebuild.container)).toContain(EN['pub.setup.recover.confirm.delete_and_rebuild']);
        expect(text(rebuild.container)).toContain(EN['pub.setup.recover.confirm.final']);
    });

    it('a delete press that failed with no code says what may still cost money (L2); a coded one keeps its sentence', async () => {
        const { deleteFailure } = await import('./PublisherWizard');
        const { recoveryFixture } = await import('./setupRecovery');
        const uncoded = deleteFailure(t, 'context deadline exceeded', recoveryFixture('server_running'));
        expect(uncoded.message).toBe(EN['wiz.build.cancelled.unsure']);
        expect(uncoded.detail).toContain('context deadline exceeded');
        const gone = deleteFailure(t, 'context deadline exceeded', recoveryFixture('nothing_billing', { billing: 'yes' }));
        expect(gone.message).toBe(EN['pub.account.cleanup_failed']);
        const coded = deleteFailure(t, 'E_RELAY_UNREACHABLE: timed out', recoveryFixture('server_running'));
        expect(coded.message).not.toBe(EN['wiz.build.cancelled.unsure']);
    });
});

describe('the account sheets, connected', () => {
    it('Cloudflare: what the company sees and a broad key are under one closed "Details"', async () => {
        const { CloudflareSheet } = await import('./addons/AccountSheets');
        const m = await rig.mount(
            <CloudflareSheet t={t} zone="example.com" extra={['Account — Billing']} onClose={() => {}} onConnected={() => {}} onDisconnected={() => {}} />,
        );
        expect(text(tid(m.container, 'cloudflare-connected'))).toBe('✓ Connected: example.com');
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(folds[0].contains(tid(m.container, 'cloudflare-sees')!)).toBe(true);
        expect(folds[0].contains(tid(m.container, 'cloudflare-broad')!)).toBe(true);
        await rig.click(btn(m.container, 'cloudflare-details'));
    });

    it('Cloudflare: on the connect form the company line is in one closed "Details"; steps 1 and 3 are their buttons', async () => {
        const { CloudflareSheet } = await import('./addons/AccountSheets');
        const m = await rig.mount(<CloudflareSheet t={t} zone={null} onClose={() => {}} onConnected={() => {}} />);
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(folds[0].contains(tid(m.container, 'cloudflare-sees')!)).toBe(true);
        expect(text(tid(m.container, 'cloudflare-steps'))).not.toContain('Make a Cloudflare account');
        // Floor 2: the cost of the domain, in the step.
        expect(text(tid(m.container, 'cloudflare-steps'))).toContain('About $10 a year.');
    });

    it('Google: the warning and what stays at Google are under one closed "Details"', async () => {
        const { GoogleSheet } = await import('./addons/AccountSheets');
        const m = await rig.mount(
            <GoogleSheet t={t} google={{ connected: true, signIn: false } as never} onClose={() => {}} onConnected={() => {}} onDisconnected={() => {}} />,
        );
        // No reassurance line before "Disconnect" (CALM-TEXT 2).
        expect(tid(m.container, 'google-disconnect-line')).toBeNull();
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(folds[0].contains(tid(m.container, 'google-warn')!)).toBe(true);
        expect(folds[0].contains(tid(m.container, 'google-left')!)).toBe(true);
    });

    it('GitHub: the end date is visible; a broad key and what stays at GitHub are under one closed "Details"', async () => {
        const { GithubSheet } = await import('./addons/AccountSheets');
        const m = await rig.mount(
            <GithubSheet
                t={t}
                github={{ connected: true, login: 'notes-family', extra: ['repo'], expiresAt: '2027-11-22T00:00:00Z' } as never}
                onClose={() => {}}
                onConnected={() => {}}
                onDisconnected={() => {}}
            />,
        );
        expect(text(tid(m.container, 'github-expires'))).toContain('2027');
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(folds[0].contains(tid(m.container, 'github-broad')!)).toBe(true);
        expect(folds[0].contains(tid(m.container, 'github-left')!)).toBe(true);
    });
});

describe('the restore question card', () => {
    it('could not check: one line and "Try again"; why nobody gets a file waits under a closed "Details"', async () => {
        const { RestoreQuestionCard } = await import('./restoreSettle');
        const m = await rig.mount(
            <RestoreQuestionCard
                t={t}
                unsettled={{ people: [], checked: false, check_error: 'relay: i/o timeout' }}
                recipients={[]}
                action={{ busy: null, outcome: null }}
                onAnswer={() => {}}
                onCheckAgain={() => {}}
            />,
        );
        expect(text(m.container)).toContain(EN['pub.restore_settle.could_not_check']);
        expect(text(btn(m.container, 'settle-check-again'))).toBe(EN['pub.restore_settle.check_again']);
        const folds = details(m.container);
        expect(folds).toHaveLength(1);
        expect(folds[0].getAttribute('open')).toBeNull();
        expect(text(folds[0])).toContain(EN['pub.restore_settle.could_not_check.until']);
        expect(text(folds[0])).toContain('i/o timeout');
    });
});
