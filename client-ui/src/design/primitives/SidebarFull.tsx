// SidebarFull — labelled vertical nav for DesktopShell.
//
// Calm by default: names and icons only. A section whose label is ''
// has no label row; a keyboard shortcut shows only while its row is
// hovered or focused; a disabled item is not drawn at all (a feature
// that is off is hidden, not shown as "OFF").

import { cloneElement, type ReactNode } from 'react';
import type { SectionId } from './icons';
import { SECTION_ICONS } from './icons';
import { mix } from '../mix';

interface Item {
    id: SectionId;
    label: string;
    shortcut?: string;
    badge?: string;
    disabled?: boolean;
    /** A small coloured dot at the row's end (the connection's state on
     *  "Connection"), named for screen readers and on hover. */
    dot?: { tone: 'good' | 'gold' | 'warn' | 'bad' | 'none'; label: string };
}

const DOT_COLOR = {
    good: 'var(--green)',
    gold: 'var(--gold)',
    warn: 'var(--amber)',
    bad: 'var(--red)',
    none: 'var(--line)',
} as const;

interface Props {
    active: SectionId;
    sections: Array<{ label: string; items: Item[] }>;
    onChange: (id: SectionId) => void;
    footer?: ReactNode;
    width?: number;
    /** Above the places (the mark and name). */
    header?: ReactNode;
    /** Between the places and the foot (a warning). */
    afterNav?: ReactNode;
}

/** The shortcut hint for the n-th item: "⌘1" on a Mac, "Ctrl+1" elsewhere. */
export function shortcutLabel(n: number): string {
    let mac = false;
    try {
        const nav = typeof navigator === 'undefined' ? undefined : navigator;
        const hint = `${nav?.platform ?? ''} ${nav?.userAgent ?? ''}`;
        mac = /Mac|iPhone|iPad|iPod/i.test(hint);
    } catch {
        /* no navigator: not a Mac */
    }
    return mac ? `⌘${n}` : `Ctrl+${n}`;
}

export function SidebarFull({
    active,
    sections,
    onChange,
    footer,
    width = 240,
    header,
    afterNav,
}: Props) {
    return (
        <aside
            style={{
                width,
                background: 'var(--bg-deep)',
                borderInlineEnd: '1px solid var(--line-soft)',
                display: 'flex',
                flexDirection: 'column',
                padding: header ? 0 : '18px 0',
                minHeight: 0,
            }}
        >
            {header}

            {sections.map((sec, si) => {
                const items = sec.items.filter((it) => !it.disabled);
                if (!items.length) return null;
                return (
                    <div key={si} style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                        {sec.label !== '' && (
                            <div
                                style={{
                                    fontFamily: 'var(--font-body)',
                                    fontSize: 12,
                                    fontWeight: 600,
                                    color: 'var(--muted)',
                                    padding: '12px 18px 6px',
                                }}
                            >
                                {sec.label}
                            </div>
                        )}
                        {items.map((it) => {
                            const on = active === it.id;
                            return (
                                <button
                                    key={it.id}
                                    type="button"
                                    className="daal-nav-item daal-hover"
                                    data-button={`nav-${it.id}`}
                                    aria-current={on ? 'page' : undefined}
                                    onClick={() => onChange(it.id)}
                                    style={{
                                        width: '100%',
                                        minHeight: 44,
                                        position: 'relative',
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 12,
                                        padding: '10px 18px',
                                        color: on ? 'var(--fg)' : 'var(--muted)',
                                        background: on
                                            ? mix('var(--gold)', 8, 'transparent')
                                            : 'transparent',
                                        borderInlineStart: `2px solid ${
                                            on ? 'var(--gold)' : 'transparent'
                                        }`,
                                        borderTop: 0,
                                        borderInlineEnd: 0,
                                        borderBottom: 0,
                                        fontFamily: 'var(--font-body)',
                                        fontSize: 14,
                                        fontWeight: on ? 600 : 500,
                                        textAlign: 'start',
                                        cursor: 'pointer',
                                    }}
                                >
                                    <span
                                        style={{
                                            width: 20,
                                            height: 20,
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            justifyContent: 'center',
                                            flexShrink: 0,
                                            color: on ? 'var(--gold-warm)' : undefined,
                                        }}
                                    >
                                        {/* An explicit size: a bare <svg> collapses
                                            to nothing in WebKitGTK. */}
                                        {cloneElement(SECTION_ICONS[it.id], { width: 20, height: 20, 'aria-hidden': true })}
                                    </span>
                                    <span style={{ flex: 1 }}>{it.label}</span>
                                    {it.badge ? (
                                        <span
                                            style={{
                                                fontFamily: 'var(--font-body)',
                                                fontSize: 11,
                                                fontWeight: 600,
                                                background: 'var(--surface-2)',
                                                color: 'var(--muted)',
                                                padding: '2px 8px',
                                                borderRadius: 'var(--r-pill)',
                                            }}
                                        >
                                            {it.badge}
                                        </span>
                                    ) : it.shortcut ? (
                                        // Out of the row's flow, at its inline end:
                                        // it shows only on hover, in the state
                                        // dot's place (the dot steps aside, see
                                        // styles.css), so the dot stays at the
                                        // row's end at rest. Its own direction
                                        // stays the page's, so the inline end is
                                        // the left in Persian; the text is LTR.
                                        <span
                                            className="daal-nav-shortcut"
                                            aria-hidden
                                            style={{
                                                position: 'absolute',
                                                insetInlineEnd: 18,
                                                top: '50%',
                                                transform: 'translateY(-50%)',
                                                pointerEvents: 'none',
                                                fontFamily: 'var(--font-body)',
                                                fontSize: 11,
                                                color: 'var(--muted)',
                                            }}
                                        >
                                            <bdi dir="ltr">{it.shortcut}</bdi>
                                        </span>
                                    ) : null}
                                    {/* The row's state at its inline end. */}
                                    {it.dot && (
                                        <span
                                            role="img"
                                            aria-label={it.dot.label}
                                            title={it.dot.label}
                                            data-dot={it.dot.tone}
                                            className={!it.badge && it.shortcut ? 'daal-nav-dot' : undefined}
                                            style={{
                                                width: 8,
                                                height: 8,
                                                borderRadius: '50%',
                                                flexShrink: 0,
                                                background: DOT_COLOR[it.dot.tone],
                                            }}
                                        />
                                    )}
                                </button>
                            );
                        })}
                    </div>
                );
            })}

            {afterNav}

            <div
                style={{
                    marginTop: 'auto',
                    padding: '14px 18px',
                    borderBlockStart: '1px solid var(--line-soft)',
                }}
            >
                {footer}
            </div>
        </aside>
    );
}
