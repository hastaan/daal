// A file whose relay another card on this phone holds
// (pack_held_by_other_card, core/trust route_ids.go). The engine refuses
// it and names the card (only for a signer this phone trusts); the add
// sheet says so in one line and offers "Replace {name}". Nothing happens
// until the person confirms the same question Remove file asks; then the
// engine puts the file it kept in that card's place, and removes the
// card only once the file is in. The sheet itself removes nothing.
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

// What the engine answers "Replace" with; a throw is "no file kept".
let replaceAnswer: () => Promise<string> = async () => ADDED;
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
    resolveTrustPrompt: async (fp: string, d: number) => {
        calls.push(`resolve:${fp}:${d}`);
        return replaceAnswer();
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
// The scanner hands over the next verdict as soon as it opens.
vi.mock('../recipient/RecipientImport', async () => {
    const R = await import('react');
    return {
        default: ({ onVerdict }: { onVerdict: (raw: string) => void }) => {
            R.useEffect(() => {
                calls.push('scan');
                onVerdict(verdicts.shift() ?? ADDED);
            }, []);
            return null;
        },
    };
});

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
    replaceAnswer = async () => ADDED;
    sealed = false;
    pasted = '';
    // The holding card (A's key, the shared name) and A's other card.
    tree = [card('aa11|Family Relay', 'aa11', 'Family Relay', ['r1', 'r2']), card('cc33|Other', 'cc33', 'Other', ['x1'])];
});
afterEach(async () => {
    await rig.unmountAll();
});

const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
// What the sheet itself deletes: never anything (the engine replaces).
const removals = () => calls.filter((c) => /^(route|publisher|sub):/.test(c));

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

    it('confirmed: the engine puts the file it kept in that card\'s place; the sheet removes nothing', async () => {
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(calls).toContain('resolve:bb22:3');
        expect(removals()).toEqual([]);
        // The way in use was that card's: dropped once the file is in.
        expect(calls.indexOf('disconnect')).toBeGreaterThan(calls.indexOf('resolve:bb22:3'));
        // The file is not read again.
        expect(calls.filter((c) => c.startsWith('importSbp:'))).toEqual(['importSbp:/staging/relay.sbp']);
        expect(m.container.textContent).toContain(t('add.done'));
        expect(m.onImported).toHaveBeenCalled();
        // Now the picked copy goes.
        expect(calls).toContain('release_opened_file:/staging/relay.sbp');
    });

    it('the engine refuses the replace: that card stays, the refusal is shown, the tunnel stays', async () => {
        replaceAnswer = async () => JSON.stringify({ Kind: 3, Reason: 'publisher_key_changed', Fingerprint: 'bb22' });
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(removals()).toEqual([]);
        expect(calls).not.toContain('disconnect');
        expect(m.container.textContent).toContain(t('trust.changed.title'));
        expect(btn(m.container, 'import-replace')).toBeNull();
        expect(m.onImported).not.toHaveBeenCalled();
    });

    it('the engine kept no file (it restarted): nothing is removed, and the same file is added again', async () => {
        replaceAnswer = async () => Promise.reject(new Error('abi: no file waiting to replace a card for bb22'));
        verdicts = [REFUSED, REFUSED];
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(removals()).toEqual([]);
        expect(calls).not.toContain('disconnect');
        expect(calls.filter((c) => c.startsWith('importSbp:'))).toHaveLength(2);
        // The engine kept it this time: the same way out again.
        expect(btn(m.container, 'import-replace')).toBeTruthy();
    });

    it('a sealed file is opened once with this phone\'s key; Replace does not open it again', async () => {
        sealed = true;
        const m = await chooseFile();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(calls.filter((c) => c === 'recipient_import_sbpx:/staging/relay.sbp')).toHaveLength(1);
        expect(calls.filter((c) => c === 'release_opened_file:/staging/relay.plain.sbp')).toHaveLength(1);
        expect(calls).toContain('resolve:bb22:3');
        expect(m.container.textContent).toContain(t('add.done'));
    });

    it('a pasted file: Replace needs no second paste', async () => {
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
        expect(calls.filter((c) => c === 'importSbpBytes')).toHaveLength(1);
        expect(calls).toContain('resolve:bb22:3');
        expect(removals()).toEqual([]);
        expect(m.container.textContent).toContain(t('add.done'));
    });

    it('a scanned code: Replace needs no second scan, and nothing goes before the file is in', async () => {
        const m = await rig.mount(<AddSheet t={t} onClose={vi.fn()} initialStep="scan" />);
        await rig.settle(10);
        expect(calls.filter((c) => c === 'scan')).toHaveLength(1);
        expect(btn(m.container, 'import-replace')).toBeTruthy();
        await rig.click(btn(m.container, 'import-replace'));
        await rig.click(btn(m.container, 'import-replace-confirm'));
        await rig.settle(10);
        expect(calls.filter((c) => c === 'scan')).toHaveLength(1);
        expect(calls).toContain('resolve:bb22:3');
        expect(removals()).toEqual([]);
        expect(m.container.textContent).toContain(t('add.done'));
    });

    it('a file whose signer this phone does not trust keeps the key warning and has no Replace', async () => {
        verdicts = [JSON.stringify({ Kind: 3, Reason: 'publisher_key_changed', Fingerprint: 'ff99' })];
        const m = await chooseFile();
        expect(m.container.textContent).toContain(t('trust.changed.title'));
        expect(btn(m.container, 'import-replace')).toBeNull();
        expect(calls.filter((c) => c.startsWith('resolve:'))).toEqual([]);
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
