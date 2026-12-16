// ScrollFade — the part of a desktop card that scrolls inside the card.
//
// On a short window (a 1366x768 laptop gives the webview about 700 px)
// the card under the bird gets less room than it needs, and WebKitGTK's
// overlay scrollbars only show on hover, so nothing said there was more
// below. While there is more below, the bottom edge fades out; scrolled
// to the end, it does not. The card's title row stays outside, so the
// card's ⋯ never scrolls away.
import { useEffect, useRef, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';

export function ScrollFade({ children, style }: { children: ReactNode; style?: CSSProperties }) {
    const box = useRef<HTMLDivElement>(null);
    const inner = useRef<HTMLDivElement>(null);
    const [more, setMore] = useState(false);
    useEffect(() => {
        const el = box.current;
        if (!el) return;
        const check = () => setMore(el.scrollHeight - el.scrollTop - el.clientHeight > 1);
        check();
        el.addEventListener('scroll', check, { passive: true });
        // The window's height and the card's content (Details opening)
        // both change what fits.
        const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(check) : null;
        ro?.observe(el);
        if (inner.current) ro?.observe(inner.current);
        return () => {
            el.removeEventListener('scroll', check);
            ro?.disconnect();
        };
    }, []);
    return (
        <div
            ref={box}
            className="d2-scroll-fade"
            data-scroll-more={more ? '' : undefined}
            style={{ flex: '0 1 auto', minHeight: 0, overflowY: 'auto', ...style }}
        >
            <div ref={inner}>{children}</div>
        </div>
    );
}
