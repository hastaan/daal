// The "left-out ways" list of an import, as ImportResult draws it
// (TW-6-TEST: the live render; the old UnavailableRoutes component was
// dead code and is gone), and an "imported" answer that stored nothing
// (UX-28-REST).
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import ImportResult, { importOutcome } from './ImportResult';
import { parseVerdict, type ImportVerdict } from '../lib/importVerdict';
import { setDeveloperModeOverride } from '../lib/devMode';
import legacyEn from '../i18n/en.json';
import en from '../i18n/d2/d2-extra.en.json';

const EN = { ...(legacyEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? k;

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    setDeveloperModeOverride(null);
    await rig.unmountAll();
});

const mixed = parseVerdict(
    JSON.stringify({
        Kind: 0,
        Fingerprint: 'ab12',
        RouteCount: 2,
        Unavailable: [
            { RouteID: 'x/tuic', Family: 'tuic', Reason: 'not_offered' },
            { RouteID: 'x/naive', Family: 'naive', Reason: 'needs_new_file' },
            { RouteID: 'x/hy2', Family: 'hysteria2', Reason: 'needs_newer_app' },
            { RouteID: 'x/ss', Family: 'shadowsocks', Reason: 'older_than_device' },
        ],
    }),
);

async function draw(v: ImportVerdict | null) {
    const o = importOutcome(t, v, null);
    if (o.kind === 'trust') throw new Error('trust');
    const m = await rig.mount(<ImportResult t={t} outcome={o} onClose={() => {}} />);
    return m.container;
}

const lines = (c: ReturnType<typeof byAttr>) => all(c!, (n) => n.tagName === 'LI').map((n) => n.textContent ?? '');

describe('the left-out ways (TW-6)', () => {
    it('a person sees only the ways they can get back, under a closed Details', async () => {
        setDeveloperModeOverride(false);
        const c = await draw(mixed);
        expect(byAttr(c, 'data-testid', 'import-done')).toBeTruthy();
        const box = byAttr(c, 'data-testid', 'unavailable-routes');
        expect(box).toBeTruthy();
        await rig.click(byAttr(c, 'data-button', 'import-partial'));
        const got = lines(box);
        expect(got).toHaveLength(2);
        expect(got.join(' ')).toContain('ask for a new file');
        expect(got.join(' ')).toContain('update Daal');
        expect(got.join(' ')).not.toMatch(/not in this file|newer one/);
    });

    it('a developer sees every left-out way', async () => {
        setDeveloperModeOverride(true);
        const c = await draw(mixed);
        const box = byAttr(c, 'data-testid', 'unavailable-routes');
        await rig.click(byAttr(c, 'data-button', 'import-partial'));
        expect(lines(box)).toHaveLength(4);
    });

    it('nothing a person can act on: no fold at all', async () => {
        setDeveloperModeOverride(false);
        const c = await draw(
            parseVerdict(JSON.stringify({ Kind: 0, RouteCount: 1, Unavailable: [{ RouteID: 'x/tuic', Family: 'tuic', Reason: 'not_offered' }] })),
        );
        expect(byAttr(c, 'data-testid', 'import-done')).toBeTruthy();
        expect(byAttr(c, 'data-testid', 'unavailable-routes')).toBeFalsy();
    });
});

describe('an "imported" answer that left no usable way (UX-28-REST)', () => {
    it('is said as not added, with the one thing to do', async () => {
        const none = parseVerdict(
            JSON.stringify({ Kind: 0, RouteCount: 0, Unavailable: [{ RouteID: 'x/naive', Family: 'naive', Reason: 'no_credentials' }] }),
        );
        const o = importOutcome(t, none, null);
        expect(o).toEqual({ kind: 'refused', text: t('add.err.reason.pack_has_no_credentials'), changed: false });
        const c = await draw(none);
        expect(byAttr(c, 'data-testid', 'import-refused')).toBeTruthy();
        expect(byAttr(c, 'data-button', 'import-connect')).toBeFalsy();
    });

    it('when the ways need a newer Daal, it says to update', () => {
        const v = parseVerdict(
            JSON.stringify({ Kind: 0, RouteCount: 0, Unavailable: [{ RouteID: 'x/hy2', Family: 'hysteria2', Reason: 'needs_newer_app' }] }),
        );
        const o = importOutcome(t, v, null);
        expect(o.kind).toBe('refused');
        expect(o.kind === 'refused' && o.text).toContain('update Daal');
    });

    it('a file that updated ways already here, or an older engine with no count, is still "added"', () => {
        const merged = parseVerdict(JSON.stringify({ Kind: 0, RouteCount: 0, Merged: 2, Unavailable: [{ RouteID: 'x', Family: 'naive', Reason: 'not_offered' }] }));
        expect(importOutcome(t, merged, null).kind).toBe('done');
        const noCount = parseVerdict(JSON.stringify({ Kind: 0, Unavailable: [{ RouteID: 'x', Family: 'naive', Reason: 'not_offered' }] }));
        expect(importOutcome(t, noCount, null).kind).toBe('done');
    });
});
