// The add button's elapsed time (M5, S8+): Persian digits and the Persian
// unit in Persian, never «در حال افزودن… (2s)».
import { describe, expect, it, vi } from 'vitest';

vi.mock('@tauri-apps/api/core', () => ({ invoke: (cmd: string) => Promise.reject(`not mocked: ${cmd}`) }));

import { addingLabel } from './PublisherRecipientsPage';
import d2En from '../i18n/d2/d2-extra.en.json';
import d2Fa from '../i18n/d2/d2-extra.fa.json';

const tr = (dict: Record<string, string>) => (k: string) => dict[k] ?? k;

describe('addingLabel', () => {
    it('reads "Adding… (12s)" in English', () => {
        expect(addingLabel(tr(d2En as Record<string, string>), 'en', 12)).toBe('Adding… (12s)');
    });

    it('has Persian digits and «ثانیه» in Persian, no Latin digit or "s"', () => {
        const fa = addingLabel(tr(d2Fa as Record<string, string>), 'fa', 12);
        expect(fa).toBe('در حال افزودن… (۱۲ ثانیه)');
        expect(fa).not.toMatch(/[0-9]|s\)/);
    });
});
