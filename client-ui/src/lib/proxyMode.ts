// proxyMode.ts — the desktop's proxy mode, as the page sees it
// (specs/desktop-proxy-mode-v1.md §4.4, §5).
//
// On a desktop the engine carries traffic through a proxy on
// 127.0.0.1:<port>, and the shell points the computer's system proxy at
// it once a route carries. The shell's `proxy_status` says whether it
// could: when it could not (KDE, XFCE, a write that did not take), the
// page shows the address to set by hand.

import type { ConnectionSummary, ProxyStatus } from '../contract/D2Contract';

const SYSTEMS = ['set', 'not_set', 'held', 'off'] as const;
const BACKENDS = ['gnome', 'windows', 'none'] as const;
const CODES = ['no_backend', 'write_failed', 'readback_mismatch'] as const;

function isObj(v: unknown): v is Record<string, unknown> {
    return typeof v === 'object' && v !== null && !Array.isArray(v);
}

/** The loopback address and nothing else: it is shown, and typed into
 *  another app. */
const LISTEN = /^127\.0\.0\.1:\d{4,5}$/;

/** `proxy_status` as the shell answers it, or undefined (Android, an
 *  older shell, anything unreadable): the page then claims nothing. */
export function parseProxyStatus(raw: unknown): ProxyStatus | undefined {
    if (!isObj(raw) || raw.mode !== 'proxy') return undefined;
    const system = SYSTEMS.find((s) => s === raw.system);
    const backend = BACKENDS.find((b) => b === raw.backend) ?? 'none';
    if (!system) return undefined;
    const code = CODES.find((c) => c === raw.code);
    return {
        capable: raw.capable === true,
        listen: typeof raw.listen === 'string' && LISTEN.test(raw.listen) ? raw.listen : '',
        system,
        backend,
        ...(code ? { code } : {}),
    };
}

/** The data plane the page should believe. The engine's own
 *  `data_plane` first ('none' = the stub). On a desktop a sing-box
 *  engine without proxy mode (`proxy_mode.capable` false) cannot carry
 *  either: the shell refuses its connect like the stub's, so the page
 *  says so up front. An engine that does not name `proxy_mode` (older)
 *  is not accused. */
export function dataPlaneOf(d: Record<string, unknown>, android: boolean): 'singbox' | 'none' | undefined {
    const dp = d.data_plane === 'none' || d.data_plane === 'singbox' ? d.data_plane : undefined;
    if (dp === 'singbox' && !android && isObj(d.proxy_mode) && d.proxy_mode.capable === false) return 'none';
    return dp;
}

/** The proxy address to show while connected on a desktop, or undefined. */
export function proxyAddress(conn: ConnectionSummary | null | undefined, android: boolean): string | undefined {
    if (android || conn?.state !== 'connected') return undefined;
    const l = conn.proxy?.listen;
    return l ? l : undefined;
}

/** Connected, and Daal could not set the system proxy: the notice with
 *  the address to set by hand. */
export function proxyNotSet(conn: ConnectionSummary | null | undefined, android: boolean): boolean {
    return proxyAddress(conn, android) !== undefined && conn?.proxy?.system === 'not_set';
}

/** Desktop: every way failed, and the shell keeps the system proxy on
 *  Daal so browsers do not go direct. Not while a route runs or is being
 *  checked: the page then shows that. */
export function proxyHolding(
    proxy: ProxyStatus | undefined,
    routeRunning: boolean | undefined,
    routeCheck: string | undefined,
): boolean {
    return proxy?.system === 'held' && routeRunning !== true && routeCheck !== 'verifying';
}

/** Split a translated line around its `{address}` so the address can be
 *  set left-to-right inside a Persian line. */
export function aroundAddress(text: string): [string, string] {
    const i = text.indexOf('{address}');
    if (i < 0) return [text, ''];
    return [text.slice(0, i), text.slice(i + '{address}'.length)];
}
