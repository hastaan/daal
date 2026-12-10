// A file whose relay another card on this phone holds
// (pack_held_by_other_card, core/trust route_ids.go). The engine refuses
// it and names the card; the add sheet says so in one line and offers
// "Replace {name}". Nothing is removed until the person confirms the
// same question Remove file asks; then that card goes as Remove file
// takes it and the same file is added again.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import type { PublisherTreeRow } from '../contract/D2Contract';

const calls: string[] = [];
let verdicts: string[] = [];
let sealed = false;
let pasted = '';

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        calls.push(`${cmd}${args?.path ? `:${String(args.path)}` : ''}`);
        if (cmd === 'stage_picked_file') return '/staging/relay.sbp';
        if (cmd === 'recipient_sbpx_sniff') return sealed;
        if (cmd === 'device_custody_is_unlocked') return true;
        if (cmd === 'recipient_import_sbpx') return '/staging/relay.plain.sbp';
        if (cmd === 'release_opened_file') return null;
        if (cmd === 'platform_clipboard_read') return pasted;
        throw new Error(`not mocked: ${cmd}`);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));
vi.mock('@tauri-apps/plugin-dialog', () => ({ open: async () => 'content://downloads/relay.sbp' }));

const HELD = { PublisherID: 'aa11', Label: 'Family Relay', RouteID: 'r1' };
const REFUSED = JSON.stringify({ Kind: 3, Reason: 'pack_held_by_other_card', Fingerprint: 'bb22', HeldBy: HELD });
const ADDED = JSON.stringify({ Kind: 0, Fingerprint: 'bb22', RouteCount: 3 });

function card(fileKey: string, publisherId: string, displayName: string, ids: string[]): PublisherTreeRow {
    return {
        fileKey,
        publisherId,
        displayName,
        trustLevel: 'pinned',
        sourceKind: 'file',
        revoked: false,
        routeCount: ids.length,
        cells: [{ routes: ids.map((routeId) => ({ routeId, publisherId })) }],
    } as unknown as PublisherTreeRow;
}
let tree: PublisherTreeRow[] = [];

const fake = {
    previewBundle: async () => ({ fingerprintHex: 'bb22', publisherName: 'Family Relay' }),
    importSbp: async (p: string) => {
        calls.push(`importSbp:${p}`);
        return verdicts.shift() ?? ADDED;
    },
    importSbpBytes: async () => {
        calls.push('importSbpBytes');
        return verdicts.shift() ?? ADDED;
    },
    listPublishers: async () => tree,
    connectionSummary: async () => ({ state: 'connected', activeRoute: { routeId: 'r2' } }),
    disconnect: async () => void calls.push('disconnect'),
    routeDelete: async (id: string) => void calls.push(`route:${id}`),
    subscriptionRemove: async (id: string) => void calls.push(`sub:${id}`),
    publisherDelete: async (id: string) => {
        calls.push(`publisher:${id}`);
        return 0;
    },
};
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));

const React = await import('react');
const { default: AddSheet } = await import('./AddSheet');
const legacyEn = (await import('../i18n/en.json')).default as Record<string, string>;
const d2En = (await import('../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const d2Fa = (await import('../i18n/d2/d2-extra.fa.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...d2En };
const t = (k: string) => EN[k] ?? k;

const BUNDLE_TEXT = 'UEsDBBQAAAAIAA' + 'Kx3mQ9vT2bN8pLr4Wc7Zy1Hd6Fg0Js5Ae9Ui2Ok8Tn3Bv7Mq4Xw1Cs6Dp0Ga5Hf9Ej2Il8Ro'.repeat(9);

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
beforeEach(() => {
    calls.length = 0;
    verdicts = [REFUSED, ADDED];
    sealed = false;
    pasted = '';
    // The holding card (A's key, the shared name) and A's other card.
    tree = [card('aa11|Family Relay', 'aa11', 'Family Relay', ['r1', 'r2']), card('cc33|Other', 'cc33', 'Other', ['x1'])];
});
afterEach(async () => {
    await rig.unmountAll();
});

const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const removals = () => calls.filter((c) => /^(route|publisher|sub):|^disconnect$/.test(c));

async function chooseFile() {
    const onImported = vi.fn();
    const m = await rig.mount(<AddSheet t={t} onClose={vi.fn()} onImported={onImported} />);
    await rig.click(btn(m.container, 'add-choose-file'));
    await rig.settle(10);
    return { ...m, onImported };
}

describe('a file whose relay another card holds', () => {
    it('says so in one line and names the card on one button; nothing is removed yet', async () => {
        const m = await chooseFile();
        const text = m.container.textContent ?? '';
        expect(text).toContain(t('add.refused.title'));
        expect(text).toContain(t('add.err.reason.pack_held_by_other_card'));
        expect(btn(m.container, 'import-replace')?.textContent).toBe('Replace Family Relay');
        expect(btn(m.container, 'import-close')).toBeTruthy();
        expect(removals()).toEqual([]);
        expect(m.onImported).not.toHaveBeenCalled();
        // The picked copy is kept while Replace may add it again.
        expect(calls).not.toContain('release_opened_file:/staging/relay.sbp');
    });

    it('Replace asks first; Cancel goes back and removes nothing', async () => {
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        expect(m.container.textContent).toContain('Remove Family Relay from this phone?');
        expect(removals()).toEqual([]);
        await rig.click(btn(m.container, 'import-replace-cancel'));
        expect(btn(m.container, 'import-replace')).toBeTruthy();
        expect(removals()).toEqual([]);
        expect(calls.filter((c) => c.startsWith('importSbp:'))).toHaveLength(1);
    });

    it('confirmed: that card goes as Remove file takes it, and the same file is added again', async () => {
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        // Its own routes (the way in use among them: the tunnel is
        // dropped first), then its publisher; the other card stays.
        expect(removals()).toEqual(['disconnect', 'route:r1', 'route:r2', 'publisher:aa11']);
        const imports = calls.filter((c) => c.startsWith('importSbp:'));
        expect(imports).toEqual(['importSbp:/staging/relay.sbp', 'importSbp:/staging/relay.sbp']);
        expect(calls.lastIndexOf('importSbp:/staging/relay.sbp')).toBeGreaterThan(calls.indexOf('publisher:aa11'));
        expect(m.container.textContent).toContain(t('add.done'));
        expect(m.onImported).toHaveBeenCalled();
        // Now the picked copy goes.
        expect(calls).toContain('release_opened_file:/staging/relay.sbp');
    });

    it('a sealed file is opened again with this phone\'s key, and its plain copy released each time', async () => {
        sealed = true;
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(calls.filter((c) => c === 'recipient_import_sbpx:/staging/relay.sbp')).toHaveLength(2);
        expect(calls.filter((c) => c === 'release_opened_file:/staging/relay.plain.sbp')).toHaveLength(2);
        expect(m.container.textContent).toContain(t('add.done'));
    });

    it('a pasted file is added again from the same text', async () => {
        pasted = BUNDLE_TEXT;
        const m = await rig.mount(<AddSheet t={t} onClose={vi.fn()} />);
        await rig.click(btn(m.container, 'add-paste'));
        await React.act(async () => {
            await new Promise((r) => setTimeout(r, 450));
        });
        await rig.settle(10);
        expect(btn(m.container, 'import-replace')).toBeTruthy();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(calls.filter((c) => c === 'importSbpBytes')).toHaveLength(2);
        expect(removals()).toContain('publisher:aa11');
        expect(m.container.textContent).toContain(t('add.done'));
    });

    it('when the list does not show that card, the line stays and there is no Replace', async () => {
        tree = [];
        const m = await chooseFile();
        expect(m.container.textContent).toContain(t('add.err.reason.pack_held_by_other_card'));
        expect(btn(m.container, 'import-replace')).toBeNull();
    });

    it('has a Persian line and button beside the English', () => {
        for (const k of ['add.err.reason.pack_held_by_other_card', 'add.held.replace']) {
            expect(d2En[k], k).toBeTruthy();
            expect(d2Fa[k], k).toBeTruthy();
        }
        expect(d2Fa['add.held.replace']).toContain('{name}');
        expect(d2Fa['add.held.replace']).not.toContain('بزنید');
    });
});
