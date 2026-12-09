// The scanner ("Scan a code"), driven in the miniDom rig (CALM-TEXT,
// recipient-add B): one line above the camera by state, the camera
// refusals in one visible line each, and the raw text of an error nothing
// matched under a closed "Details".
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';

let sessionThrows = 'socket closed by the bridge at 0x7f';
vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string) => {
        if (cmd === 'recipient_qr_session_new') throw new Error(sessionThrows);
        throw new Error(`not mocked: ${cmd}`);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const React = await import('react');
const { default: RecipientImport } = await import('./RecipientImport');
const { setDeveloperModeOverride } = await import('../lib/devMode');
const legacyEn = (await import('../i18n/en.json')).default as Record<string, string>;
const d2En = (await import('../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...d2En };
const t = (k: string) => EN[k] ?? k;

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    setDeveloperModeOverride(null);
    vi.unstubAllGlobals();
});

const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const byText = (root: FakeNode, text: string) => all(root, (n) => n.nodeName === 'BUTTON' && (n.textContent ?? '') === text)[0];

describe('the scanner says one thing at a time', () => {
    it('a phone with no camera API: the camera line, no instruction above it, and "Paste text"', async () => {
        vi.stubGlobal('navigator', { userAgent: 'node' });
        const m = await rig.mount(<RecipientImport t={t} onVerdict={vi.fn()} onUsePaste={vi.fn()} />);
        await rig.settle(6);
        const text = m.container.textContent ?? '';
        expect(text).toContain(t('scan.cam.unavailable.title'));
        expect(text).not.toContain(t('scan.lede'));
        expect(btn(m.container, 'scan-use-paste')).toBeTruthy();
    });

    it('a camera blocked for good: "Allow the camera for Daal in Settings." is in view (floor 7)', async () => {
        vi.stubGlobal('navigator', {
            userAgent: 'node',
            mediaDevices: { getUserMedia: async () => Promise.reject(Object.assign(new Error('no'), { name: 'NotAllowedError' })) },
            permissions: { query: async () => ({ state: 'denied' }) },
        });
        const m = await rig.mount(<RecipientImport t={t} onVerdict={vi.fn()} onUsePaste={vi.fn()} />);
        await rig.settle(6);
        const text = m.container.textContent ?? '';
        expect(text).toContain('Allow the camera for Daal in Settings.');
        expect(text).not.toContain(t('scan.lede'));
        // The developer-only explanation under it is gone for everyone.
        expect(text).not.toContain('Permissions');
    });

    it('an error nothing matches: "Scan failed", the general line, the raw text only under a closed "Details"', async () => {
        vi.stubGlobal('navigator', { userAgent: 'node' });
        setDeveloperModeOverride(true);
        const m = await rig.mount(<RecipientImport t={t} onVerdict={vi.fn()} />);
        await rig.click(all(m.container, (n) => n.getAttribute('role') === 'tab' && n.textContent === t('scan.mode.paste'))[0]);
        const frame = 'AQA' + 'Lm4Rt8Vx2Bz6Nc0Qe3Gs7Jw1Hy5Ku9Pa'.repeat(4) + 'ABCDE';
        await rig.type(all(m.container, (n) => n.nodeName === 'TEXTAREA')[0], frame);
        await rig.click(byText(m.container, t('scan.paste.feed')));
        await rig.settle(6);
        const text = m.container.textContent ?? '';
        expect(text).toContain(t('scan.err.title'));
        expect(text).toContain(t('add.err.other'));
        expect(text).not.toContain('socket closed');
        // No instruction while the error panel speaks.
        expect(text).not.toContain(t('scan.lede'));
        await rig.click(btn(m.container, 'scan-error-raw'));
        expect(m.container.textContent).toContain(sessionThrows);
        void React;
    });

    it('an error on the camera: the panel has "Paste text", the way on once the camera has stopped', async () => {
        vi.stubGlobal('navigator', { userAgent: 'node' });
        setDeveloperModeOverride(true);
        const onUsePaste = vi.fn();
        const m = await rig.mount(<RecipientImport t={t} onVerdict={vi.fn()} onUsePaste={onUsePaste} />);
        // The error comes from a lane; the panel shows it under the camera too.
        await rig.click(all(m.container, (n) => n.getAttribute('role') === 'tab' && n.textContent === t('scan.mode.paste'))[0]);
        const frame = 'AQA' + 'Lm4Rt8Vx2Bz6Nc0Qe3Gs7Jw1Hy5Ku9Pa'.repeat(4) + 'ABCDE';
        await rig.type(all(m.container, (n) => n.nodeName === 'TEXTAREA')[0], frame);
        await rig.click(byText(m.container, t('scan.paste.feed')));
        await rig.settle(6);
        expect(btn(m.container, 'scan-error-use-paste')).toBeNull();
        await rig.click(all(m.container, (n) => n.getAttribute('role') === 'tab' && n.textContent === t('scan.mode.camera'))[0]);
        await rig.settle(6);
        expect(m.container.textContent).toContain(t('scan.err.title'));
        await rig.click(btn(m.container, 'scan-error-use-paste'));
        expect(onUsePaste).toHaveBeenCalled();
    });
});
