// Start at login (desktop packaging spec M1.4): the shell's
// `autostart_status` / `autostart_set` answer, `{available, enabled,
// blocked_by_os}`, read into the contract's shape. Anything else (an
// older shell, a plain browser) reads as "not available", which hides
// the Settings row rather than showing a switch that does nothing.
import type { AutostartStatus } from '../contract/D2Contract';

export const AUTOSTART_UNAVAILABLE: AutostartStatus = { available: false, enabled: false, blockedByOs: false };

export function parseAutostart(raw: unknown): AutostartStatus {
    if (!raw || typeof raw !== 'object') return AUTOSTART_UNAVAILABLE;
    const o = raw as Record<string, unknown>;
    if (o.available !== true) return AUTOSTART_UNAVAILABLE;
    const blockedByOs = o.blocked_by_os === true;
    return {
        available: true,
        // An entry the person or the OS turned off reads off.
        enabled: o.enabled === true && !blockedByOs,
        blockedByOs,
    };
}
