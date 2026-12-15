// oldWebView — fallbacks for Android web views older than Chrome 88.
//
// The screens are built for Chrome 83 (vite.config.ts `build.target`),
// because a phone whose web view was never updated keeps the one it was
// sold with, and in Iran the store that updates it is often out of
// reach. A web view from 83 to 87 runs the code, but three things it
// does not know would still spoil the screens:
//
//   - `gap` on a flex box (Chrome 84): rows, icons and buttons lose
//     their spacing. Nearly every screen spaces its rows this way.
//   - `inset`, `inset-inline-start`, `margin-inline`, `padding-block`
//     and the other logical shorthands (Chrome 87) written as inline
//     styles: overlays lose their size, toasts and badges their place.
//   - unprefixed `appearance` (Chrome 84): buttons get the system look.
//
// Each fallback is installed only when its feature test fails, so an
// up-to-date web view runs exactly what it ran before. The CSS files
// avoid these properties themselves (oldWebView.test.ts holds them to
// that), and `index.html` carries the guard that tells a person to
// update the web view when the app cannot start at all.

/** Split a CSS value at its top-level spaces:
 *  "calc(100% - 8px) 0" → ["calc(100% - 8px)", "0"]. */
export function splitValue(value: string): string[] {
    const out: string[] = [];
    let depth = 0;
    let cur = '';
    for (const ch of value.trim()) {
        if (ch === '(') depth += 1;
        if (ch === ')') depth -= 1;
        if (depth === 0 && /\s/.test(ch)) {
            if (cur) out.push(cur);
            cur = '';
        } else {
            cur += ch;
        }
    }
    if (cur) out.push(cur);
    return out;
}

/** top, right, bottom, left of a one-to-four value box shorthand. An
 *  empty value clears all four, as React does when it removes a style. */
export function fourSides(value: string): [string, string, string, string] {
    const p = splitValue(value);
    const top = p[0] ?? '';
    const right = p[1] ?? top;
    const bottom = p[2] ?? top;
    return [top, right, bottom, p[3] ?? right];
}

/** start, end of a one-or-two value logical shorthand. */
export function twoSides(value: string): [string, string] {
    const p = splitValue(value);
    const start = p[0] ?? '';
    return [start, p[1] ?? start];
}

type Style = Record<string, unknown>;

/** The inline-start/end insets each style was given, so they can be
 *  placed again when the page turns between left-to-right and
 *  right-to-left (a language change). */
const inlineInsets = new WeakMap<object, { start: string; end: string }>();

function placeInline(style: Style, rtl: boolean): void {
    const s = inlineInsets.get(style);
    if (!s) return;
    style.left = rtl ? s.end : s.start;
    style.right = rtl ? s.start : s.end;
}

function setInline(style: Style, side: 'start' | 'end' | 'both', value: string, rtl: boolean): void {
    const s = inlineInsets.get(style) ?? { start: '', end: '' };
    if (side === 'both') [s.start, s.end] = twoSides(value);
    else s[side] = value;
    inlineInsets.set(style, s);
    placeInline(style, rtl);
}

/**
 * Teach a style object the newer property names by writing the older
 * ones they stand for. React sets an inline style as `style[name] =
 * value`; on a web view without, say, `inset`, that assignment is lost.
 * With these setters it lands on `top`/`right`/`bottom`/`left` instead.
 * Logical inline insets follow the page direction from `isRtl`.
 *
 * Only names a live style object (`known`) does not answer to are
 * added. Chrome answers a known property on the style object itself,
 * ahead of the prototype, so a setter on the prototype is reached only
 * for a name the web view does not know.
 */
export function addStyleFallbacks(proto: object, known: object, isRtl: () => boolean): string[] {
    const sides = (names: [string, string]) => (style: Style, v: string) => {
        const [a, b] = twoSides(v);
        style[names[0]] = a;
        style[names[1]] = b;
    };
    const setters: Record<string, (style: Style, v: string) => void> = {
        inset: (style, v) => {
            [style.top, style.right, style.bottom, style.left] = fourSides(v);
        },
        insetBlock: sides(['top', 'bottom']),
        insetBlockStart: (style, v) => {
            style.top = v;
        },
        insetBlockEnd: (style, v) => {
            style.bottom = v;
        },
        insetInline: (style, v) => setInline(style, 'both', v, isRtl()),
        insetInlineStart: (style, v) => setInline(style, 'start', v, isRtl()),
        insetInlineEnd: (style, v) => setInline(style, 'end', v, isRtl()),
        marginInline: sides(['marginInlineStart', 'marginInlineEnd']),
        marginBlock: sides(['marginBlockStart', 'marginBlockEnd']),
        paddingInline: sides(['paddingInlineStart', 'paddingInlineEnd']),
        paddingBlock: sides(['paddingBlockStart', 'paddingBlockEnd']),
        appearance: (style, v) => {
            style.webkitAppearance = v;
        },
    };
    const added: string[] = [];
    for (const [name, set] of Object.entries(setters)) {
        if (name in known) continue;
        Object.defineProperty(proto, name, {
            configurable: true,
            get: () => '',
            set(this: Style, v: unknown) {
                set(this, v == null ? '' : String(v));
            },
        });
        added.push(name);
    }
    return added;
}

/** Put every inline-start/end inset back on its side after the page
 *  direction changed. */
function replaceInlineInsets(rtl: boolean): void {
    document.querySelectorAll<HTMLElement>('[style]').forEach((el) => {
        placeInline(el.style as unknown as Style, rtl);
    });
}

// ---- flex gap --------------------------------------------------------

/** Whether `gap` spaces the items of a flex box here (Chrome 84+). */
function flexGapWorks(): boolean {
    const box = document.createElement('div');
    box.style.cssText =
        'display:flex;flex-direction:column;row-gap:1px;position:absolute;visibility:hidden';
    box.appendChild(document.createElement('div'));
    box.appendChild(document.createElement('div'));
    document.body.appendChild(box);
    const works = box.scrollHeight === 1;
    box.remove();
    return works;
}

const LENGTH = /^\d+(\.\d+)?(px|%)$/;

/** A plain length, or '' for none ("normal", "0px", anything odd). */
function gapLength(v: string): string {
    return LENGTH.test(v) && parseFloat(v) !== 0 ? v : '';
}

export interface FlexFacts {
    display: string;
    flexDirection: string;
    flexWrap: string;
    columnGap: string;
    rowGap: string;
}

/**
 * The name of the spacing a flex box needs, from its computed style:
 * "row|8px|0|wrap" and the like, or '' when it needs none. Boxes with
 * the same name share one CSS rule (`gapRule`).
 */
export function gapKey(cs: FlexFacts): string {
    if (cs.display !== 'flex' && cs.display !== 'inline-flex') return '';
    const column = cs.flexDirection.startsWith('column');
    const c = column ? '' : gapLength(cs.columnGap);
    const r = gapLength(cs.rowGap);
    const wrap = !column && cs.flexWrap !== 'nowrap';
    if (!c && !(column || wrap ? r : '')) return '';
    return [cs.flexDirection, c || '0', column || wrap ? r || '0' : '0', wrap ? 'wrap' : ''].join('|');
}

/**
 * The CSS that spaces a box marked with `key`: a margin on every item
 * after the first, on the side the gap would be. A wrapping row also
 * gives every item the row gap above it (the first line too, a small
 * price for not measuring lines). The rule is as weak as one class, so
 * an item's own margin from a class or an inline style still wins.
 */
export function gapRule(key: string): string {
    const [dir, c, r] = key.split('|');
    const sel = `[data-fgap="${key}"]`;
    const rules: string[] = [];
    if (dir === 'column' || dir === 'column-reverse') {
        const side = dir === 'column' ? 'margin-block-start' : 'margin-block-end';
        rules.push(`${sel}>*+*{${side}:${r}}`);
        return rules.join('');
    }
    if (c !== '0') {
        const side = dir === 'row-reverse' ? 'margin-inline-end' : 'margin-inline-start';
        rules.push(`${sel}>*+*{${side}:${c}}`);
    }
    if (r !== '0') rules.push(`${sel}>*{margin-block-start:${r}}`);
    return rules.join('');
}

function installFlexGapFallback(): void {
    // First in <head>, so the app's own rules come later and win a tie.
    const sheet = document.createElement('style');
    sheet.setAttribute('data-fgap-rules', '');
    document.head.insertBefore(sheet, document.head.firstChild);
    const known = new Set<string>();

    const mark = (el: Element) => {
        const key = gapKey(getComputedStyle(el));
        if (key && !known.has(key)) {
            known.add(key);
            sheet.appendChild(document.createTextNode(gapRule(key)));
        }
        if ((el.getAttribute('data-fgap') ?? '') === key) return;
        if (key) el.setAttribute('data-fgap', key);
        else el.removeAttribute('data-fgap');
    };

    const pending = new Set<Element>();
    let queued = false;
    const flush = () => {
        queued = false;
        const els = [...pending];
        pending.clear();
        for (const el of els) if (el.isConnected) mark(el);
    };
    const add = (el: Element, deep: boolean) => {
        pending.add(el);
        if (deep) el.querySelectorAll('*').forEach((d) => pending.add(d));
        if (!queued) {
            queued = true;
            requestAnimationFrame(flush);
        }
    };

    add(document.body, true);
    new MutationObserver((records) => {
        for (const rec of records) {
            if (rec.type === 'attributes') add(rec.target as Element, false);
            else rec.addedNodes.forEach((n) => n.nodeType === 1 && add(n as Element, true));
        }
    }).observe(document.body, {
        subtree: true,
        childList: true,
        attributes: true,
        attributeFilter: ['style', 'class'],
    });
}

/** Install whichever fallbacks this web view needs. Call once, before
 *  the first render. */
export function installOldWebViewFallbacks(): void {
    if (typeof document === 'undefined' || typeof CSSStyleDeclaration === 'undefined') return;
    try {
        const rtl = () => document.documentElement.dir === 'rtl';
        const added = addStyleFallbacks(
            CSSStyleDeclaration.prototype,
            document.createElement('div').style,
            rtl,
        );
        if (added.includes('insetInlineStart')) {
            new MutationObserver(() => replaceInlineInsets(rtl())).observe(document.documentElement, {
                attributes: true,
                attributeFilter: ['dir'],
            });
        }
        if (!flexGapWorks()) installFlexGapFallback();
    } catch {
        // A fallback that fails leaves the screen as the web view draws
        // it; it must never stop the app from starting.
    }
}

/** Tell the guard in index.html that the app started, and take down its
 *  "update the web view" line if a slow start already showed it. */
export function markAppStarted(): void {
    if (typeof window === 'undefined') return;
    (window as unknown as { __daalStarted?: boolean }).__daalStarted = true;
    document.getElementById('daal-old-webview')?.remove();
}
