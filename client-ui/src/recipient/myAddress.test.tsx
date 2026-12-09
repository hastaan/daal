// "My Daal address" (spec C4.4 and G.2, this wave): made as it opens,
// shown in groups, copied with a toast; on Android "Send address" opens
// the share sheet (share_text) and Copy is second; a shell without
// share_text copies instead.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';

const calls: string[] = [];
let identity: { address: string; fingerprint_hex: string; created_at_unix: number } | null = null;
let shareWorks = true;
let level = 'hardware';
let unlockError: string | null = null;

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        calls.push(cmd);
        if (cmd === 'recipient_identity_get') return identity;
        if (cmd === 'recipient_identity_get_or_create') {
            identity = { address: 'daal1qm3n8v2kc5xy', fingerprint_hex: 'ab', created_at_unix: 1 };
            return identity;
        }
        if (cmd === 'device_custody_level') return level;
        if (cmd === 'device_custody_is_unlocked') return level !== 'session_passphrase';
        if (cmd === 'device_custody_unlock') {
            calls.push(`unlock:${String(args?.passphrase)}`);
            if (unlockError) throw new Error(unlockError);
            return null;
        }
        if (cmd === 'share_text') {
            if (!shareWorks) throw new Error('command share_text not found');
            calls.push(`share:${String(args?.text)}`);
            return null;
        }
        throw new Error(`not mocked: ${cmd}`);
    },
}));

const { default: MyAddress, groupAddress } = await import('./MyAddress');
const legacyEn = (await import('../i18n/en.json')).default as Record<string, string>;
const d2En = (await import('../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...d2En };
const t = (k: string) => EN[k] ?? k;

let rig: Rig;
let copied: string[] = [];
beforeAll(() => {
    rig = createRig();
});
beforeEach(() => {
    calls.length = 0;
    identity = null;
    shareWorks = true;
    level = 'hardware';
    unlockError = null;
    copied = [];
    vi.stubGlobal('navigator', {
        userAgent: 'Mozilla/5.0 (Linux; Android 10)',
        clipboard: { writeText: async (s: string) => void copied.push(s) },
    });
});
afterEach(async () => {
    await rig.unmountAll();
    vi.unstubAllGlobals();
});

const btn = (root: Parameters<typeof byAttr>[0], id: string) => byAttr(root, 'data-button', id);

describe('My Daal address', () => {
    it('groups it as daal1 then fours', () => {
        expect(groupAddress('daal1qm3n8v2kc5xy')).toBe('daal1 qm3n 8v2k c5xy');
        expect(groupAddress('daal1 qm3n\n8v2k')).toBe('daal1 qm3n 8v2k');
    });

    it('is made as the sheet opens: no "Create" tap', async () => {
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        expect(calls).toContain('recipient_identity_get_or_create');
        expect(btn(m.container, 'create-address')).toBeNull();
        expect(m.container.textContent).toContain('daal1 qm3n 8v2k c5xy');
    });

    it('with a session passphrase not entered yet, the field and "Create" stay', async () => {
        level = 'session_passphrase';
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        expect(calls).not.toContain('recipient_identity_get_or_create');
        expect(btn(m.container, 'create-address')).toBeTruthy();
    });

    it('an address that exists on a locked password: the field and "Unlock" show beside it', async () => {
        // A sealed file that hits "Daal is locked" sends people here; the
        // address already exists then, so the unlock must be drawn with it.
        level = 'session_passphrase';
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        expect(m.container.textContent).toContain('daal1 abcd');
        expect(btn(m.container, 'create-address')).toBeNull();
        expect(btn(m.container, 'unlock-address')).toBeTruthy();
        await rig.type(byAttr(m.container, 'type', 'password'), 'secret-pass');
        await rig.click(btn(m.container, 'unlock-address'));
        expect(calls).toContain('unlock:secret-pass');
        expect(btn(m.container, 'unlock-address')).toBeNull();
        expect(m.container.textContent).toContain('daal1 abcd');
    });

    it('a wrong password on "Unlock": the plain line under the button, never the engine\'s English (RV2-1)', async () => {
        // device_custody.rs answers a wrong password with the bare text
        // 'wrong passphrase'; on a Persian screen that was Latin text in red.
        level = 'session_passphrase';
        unlockError = 'wrong passphrase';
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        await rig.type(byAttr(m.container, 'type', 'password'), 'secret-pass');
        await rig.click(btn(m.container, 'unlock-address'));
        await rig.settle(2);
        const alert = byAttr(m.container, 'role', 'alert');
        expect(alert?.textContent).toBe(EN['pub.custody.unlock.wrong']);
        expect(m.container.textContent).not.toContain('wrong passphrase');
        // The field and button stay, so the person can type it again; the
        // line sits under the button, after the address.
        expect(btn(m.container, 'unlock-address')).toBeTruthy();
        const order = all(m.container, () => true);
        const at = (n: ReturnType<typeof byAttr>) => order.indexOf(n!);
        expect(at(btn(m.container, 'unlock-address'))).toBeLessThan(at(alert));
        expect(at(byAttr(m.container, 'data-testid', 'my-address'))).toBeLessThan(at(alert));
        await rig.click(btn(m.container, 'address-reinstall'));
        expect(byAttr(m.container, 'data-raw', 'true')).toBeNull();
    });

    it('any other unlock failure: the general line, the raw text only under Details', async () => {
        level = 'session_passphrase';
        unlockError = 'keystore: io error 5';
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        await rig.type(byAttr(m.container, 'type', 'password'), 'secret-pass');
        await rig.click(btn(m.container, 'unlock-address'));
        await rig.settle(2);
        expect(byAttr(m.container, 'role', 'alert')?.textContent).toBe(EN['add.err.other']);
        expect(m.container.textContent).not.toContain('keystore');
        // One fold on the sheet: the raw text sits in the existing
        // "Details", closed until opened.
        expect(byAttr(m.container, 'data-raw', 'true')).toBeNull();
        await rig.click(btn(m.container, 'address-reinstall'));
        expect(byAttr(m.container, 'data-raw', 'true')?.textContent).toBe('keystore: io error 5');
    });

    it('an address that exists and is not locked: no unlock field', async () => {
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        expect(btn(m.container, 'unlock-address')).toBeNull();
        expect(byAttr(m.container, 'type', 'password')).toBeNull();
    });

    it('on Android: "Send address" opens the share sheet and says nothing; Copy copies and says Copied', async () => {
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        await rig.click(btn(m.container, 'send-address'));
        expect(calls).toContain('share:daal1abcd');
        expect(m.container.textContent).not.toContain('Copied');
        await rig.click(btn(m.container, 'copy-address'));
        expect(copied).toEqual(['daal1abcd']);
        expect(m.container.textContent).toContain('Copied');
    });

    it('an older shell without share_text: "Send address" copies instead, and says so', async () => {
        shareWorks = false;
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        await rig.click(btn(m.container, 'send-address'));
        expect(copied).toEqual(['daal1abcd']);
        expect(m.container.textContent).toContain('Copied');
    });

    it('away from Android: Copy is the one button', async () => {
        vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (X11; Linux x86_64)', clipboard: { writeText: async () => {} } });
        identity = { address: 'daal1abcd', fingerprint_hex: 'ab', created_at_unix: 1 };
        const m = await rig.mount(<MyAddress t={t} />);
        await rig.settle(6);
        expect(btn(m.container, 'send-address')).toBeNull();
        expect(btn(m.container, 'copy-address')).toBeTruthy();
    });
});
