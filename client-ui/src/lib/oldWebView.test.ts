/// <reference types="vite/client" />
import { describe, expect, it } from 'vitest';
// The UI package carries no Node typings.
// @ts-expect-error node built-in, untyped here
import { readFileSync } from 'node:fs';
// @ts-expect-error node built-in, untyped here
import { fileURLToPath } from 'node:url';
import { addStyleFallbacks, fourSides, gapKey, gapRule, splitValue, twoSides } from './oldWebView';
import { firstFulfilled } from '../publisher/helperIp';

describe('value splitting', () => {
    it('splits at top-level spaces only', () => {
        expect(splitValue(' calc(100% - 8px)  0 ')).toEqual(['calc(100% - 8px)', '0']);
        expect(splitValue('')).toEqual([]);
    });
    it('expands a box shorthand like CSS does', () => {
        expect(fourSides('0px')).toEqual(['0px', '0px', '0px', '0px']);
        expect(fourSides('1px 2px')).toEqual(['1px', '2px', '1px', '2px']);
        expect(fourSides('1px 2px 3px')).toEqual(['1px', '2px', '3px', '2px']);
        expect(fourSides('1px 2px 3px 4px')).toEqual(['1px', '2px', '3px', '4px']);
        expect(fourSides('')).toEqual(['', '', '', '']);
        expect(twoSides('8px')).toEqual(['8px', '8px']);
        expect(twoSides('8px auto')).toEqual(['8px', 'auto']);
    });
});

describe('style fallbacks', () => {
    // A style object of an old web view: knows the physical and the
    // logical longhand names, not the shorthands from Chrome 87.
    function oldStyle(rtl: { on: boolean }) {
        class Style {
            [k: string]: unknown;
        }
        const known = { top: '', left: '', marginInlineStart: '', webkitAppearance: '' };
        const added = addStyleFallbacks(Style.prototype, known, () => rtl.on);
        return { style: new Style() as Record<string, unknown>, added };
    }

    it('adds only the names the web view lacks', () => {
        const { added } = oldStyle({ on: false });
        expect(added).toContain('inset');
        expect(added).toContain('insetInlineStart');
        expect(added).toContain('appearance');
        const modern = addStyleFallbacks(class {}.prototype, { inset: '', appearance: '' }, () => false);
        expect(modern).not.toContain('inset');
        expect(modern).not.toContain('appearance');
    });

    it('writes the physical sides', () => {
        const { style } = oldStyle({ on: false });
        style.inset = '0px';
        expect([style.top, style.right, style.bottom, style.left]).toEqual(['0px', '0px', '0px', '0px']);
        style.insetBlockEnd = '10px';
        expect(style.bottom).toBe('10px');
        style.marginInline = 'auto';
        expect([style.marginInlineStart, style.marginInlineEnd]).toEqual(['auto', 'auto']);
        style.paddingBlock = '4px 6px';
        expect([style.paddingBlockStart, style.paddingBlockEnd]).toEqual(['4px', '6px']);
        style.appearance = 'none';
        expect(style.webkitAppearance).toBe('none');
        style.inset = '';
        expect([style.top, style.right, style.bottom, style.left]).toEqual(['', '', '', '']);
    });

    it('puts inline-start on the left in English and on the right in Persian', () => {
        const rtl = { on: false };
        const { style } = oldStyle(rtl);
        style.insetInlineStart = '16px';
        style.insetInlineEnd = '24px';
        expect([style.left, style.right]).toEqual(['16px', '24px']);
        rtl.on = true;
        style.insetInlineStart = '16px';
        expect([style.left, style.right]).toEqual(['24px', '16px']);
        style.insetInlineEnd = '';
        expect([style.left, style.right]).toEqual(['', '16px']);
    });
});

describe('flex gap fallback', () => {
    const facts = (o: Partial<Parameters<typeof gapKey>[0]>) => ({
        display: 'flex',
        flexDirection: 'row',
        flexWrap: 'nowrap',
        columnGap: 'normal',
        rowGap: 'normal',
        ...o,
    });

    it('marks only flex boxes with a gap', () => {
        expect(gapKey(facts({ display: 'block', columnGap: '8px' }))).toBe('');
        expect(gapKey(facts({ display: 'grid', columnGap: '8px' }))).toBe('');
        expect(gapKey(facts({}))).toBe('');
        expect(gapKey(facts({ columnGap: '0px', rowGap: '0px' }))).toBe('');
        // A row that does not wrap has no use for the row gap.
        expect(gapKey(facts({ rowGap: '8px' }))).toBe('');
    });

    it('spaces items on the side the gap would be', () => {
        const row = gapKey(facts({ columnGap: '8px', rowGap: '8px' }));
        expect(row).toBe('row|8px|0|');
        expect(gapRule(row)).toBe('[data-fgap="row|8px|0|"]>*+*{margin-inline-start:8px}');

        const rev = gapKey(facts({ flexDirection: 'row-reverse', columnGap: '4px' }));
        expect(gapRule(rev)).toContain('margin-inline-end:4px');

        const col = gapKey(facts({ flexDirection: 'column', columnGap: '12px', rowGap: '12px' }));
        expect(col).toBe('column|0|12px|');
        expect(gapRule(col)).toBe('[data-fgap="column|0|12px|"]>*+*{margin-block-start:12px}');

        const wrap = gapKey(facts({ flexWrap: 'wrap', columnGap: '6px', rowGap: '10px' }));
        expect(gapRule(wrap)).toBe(
            '[data-fgap="row|6px|10px|wrap"]>*+*{margin-inline-start:6px}' +
                '[data-fgap="row|6px|10px|wrap"]>*{margin-block-start:10px}',
        );
    });

    it('ignores values it cannot put in a selector safely', () => {
        expect(gapKey(facts({ columnGap: 'calc(1px + 2px)' }))).toBe('');
        expect(gapKey(facts({ columnGap: '8px"]{x' }))).toBe('');
    });
});

describe('Promise.any stand-in', () => {
    it('takes the first success and fails only when all fail', async () => {
        const never = new Promise<string>(() => undefined);
        await expect(firstFulfilled([Promise.reject(new Error('a')), Promise.resolve('b'), never])).resolves.toBe('b');
        await expect(firstFulfilled([Promise.reject(new Error('a')), Promise.reject(new Error('b'))])).rejects.toThrow();
        await expect(firstFulfilled([])).rejects.toThrow();
    });
});

describe('stylesheets an old web view can read', () => {
    // The build lowers `inset`, but not these: a web view before Chrome 87
    // or 88 drops the declaration, or with a selector the whole rule.
    // Inline styles get the runtime fallbacks; the CSS files must avoid
    // them.
    const DROPPED =
        /(^|[\s;{])(margin-inline|margin-block|padding-inline|padding-block|inset-inline|inset-block|inset-inline-start|inset-inline-end|inset-block-start|inset-block-end|border-inline|border-block|aspect-ratio)\s*:|:(is|where|has)\(/;
    const read = (rel: string): string => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8');
    for (const rel of ['../styles.css', '../styles.d2.css', '../styles.tokens.css', '../design/tokens.css']) {
        it(rel, () => {
            const css = read(rel).replace(/\/\*[\s\S]*?\*\//g, '');
            const bad = css.split('\n').filter((l) => DROPPED.test(l));
            expect(bad).toEqual([]);
        });
    }
});

describe('inline styles an old web view can read', () => {
    // addStyleFallbacks covers the logical insets, margins and paddings
    // and `appearance`. These have no fallback: before Chrome 87/88 the
    // assignment is lost, so the screens must not set them inline.
    const DROPPED = /\b(aspectRatio|borderInline|borderBlock)\s*:/;
    const files = import.meta.glob(['../**/*.tsx', '../**/*.ts', '!../**/*.test.*'], {
        query: '?raw',
        import: 'default',
        eager: true,
    }) as Record<string, string>;
    it('finds the source files', () => {
        expect(Object.keys(files).length).toBeGreaterThan(50);
    });
    it('no inline property without a fallback', () => {
        const bad = Object.entries(files).flatMap(([name, src]) =>
            src
                .split('\n')
                .filter((l) => DROPPED.test(l) && !/^\s*(\/\/|\*)/.test(l))
                .map((l) => `${name}: ${l.trim()}`),
        );
        expect(bad).toEqual([]);
    });
});

describe('the guard in index.html', () => {
    const html = readFileSync(fileURLToPath(new URL('../../index.html', import.meta.url)), 'utf8') as string;
    const vite = readFileSync(fileURLToPath(new URL('../../vite.config.ts', import.meta.url)), 'utf8') as string;
    const script = /<script>([\s\S]*?)<\/script>/.exec(html)?.[1] ?? '';

    /** Run the guard with a given user agent; returns the lines it shows after every timer fired. */
    function run(ua: string, started = false): string[] {
        const timers: Array<() => void> = [];
        const shown: string[] = [];
        const el = (): Record<string, unknown> => {
            const kids: Array<Record<string, unknown>> = [];
            return {
                setAttribute: () => undefined,
                appendChild: (k: Record<string, unknown>) => kids.push(k),
                kids,
            };
        };
        const body = {
            appendChild: (box: { kids: Array<{ kids: Array<{ t: string }> }> }) =>
                box.kids.forEach((p) => shown.push(p.kids[0].t)),
        };
        const document = {
            body,
            getElementById: () => null,
            createElement: (tag: string) => (tag === 'script' ? { noModule: false } : el()),
            createTextNode: (t: string) => ({ t }),
            addEventListener: () => undefined,
        };
        const window = { __daalStarted: started, addEventListener: () => undefined };
        new Function('navigator', 'document', 'window', 'setTimeout', script)(
            { userAgent: ua },
            document,
            window,
            (f: () => void) => timers.push(f),
        );
        timers.forEach((f) => f());
        return shown;
    }

    it('uses the same Chrome floor as the build', () => {
        const target = /'chrome(\d+)'/.exec(vite)?.[1];
        expect(target).toBeDefined();
        expect(script).toContain(`+c[1] >= ${target}`);
    });
    it('never shows on a current web view, however slow the start', () => {
        expect(run('Mozilla/5.0 (Linux; Android 8.1.0; SM-A530F; wv) Chrome/120.0.6099.230 Mobile')).toEqual([]);
        expect(run('Mozilla/5.0 (Linux; Android 11; SM-A125F; wv) Chrome/83.0.4103.106 Mobile')).toEqual([]);
    });
    it('names both apps on Android 7-9, the web view app on 10 and later', () => {
        expect(run('Mozilla/5.0 (Linux; Android 9; SM-A505F; wv) Chrome/69.0.3497.100 Mobile')[1]).toBe(
            'To use Daal, update Chrome and Android System WebView.',
        );
        expect(run('Mozilla/5.0 (Linux; Android 10; SM-A105F; wv) Chrome/74.0.3729.186 Mobile')[1]).toBe(
            'To use Daal, update Android System WebView.',
        );
    });
    it('stays down once the app started', () => {
        expect(run('Mozilla/5.0 (Linux; Android 9; wv) Chrome/69.0 Mobile', true)).toEqual([]);
    });
});
