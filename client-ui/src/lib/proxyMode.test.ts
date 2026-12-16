import { describe, expect, it } from 'vitest';
import { aroundAddress, dataPlaneOf, parseProxyStatus, proxyAddress, proxyNotSet } from './proxyMode';
import type { ConnectionSummary } from '../contract/D2Contract';

describe('proxy_status', () => {
    it('reads the shell answer', () => {
        expect(
            parseProxyStatus({ mode: 'proxy', capable: true, listen: '127.0.0.1:23456', system: 'not_set', backend: 'gnome', code: 'readback_mismatch' }),
        ).toEqual({ capable: true, listen: '127.0.0.1:23456', system: 'not_set', backend: 'gnome', code: 'readback_mismatch' });
        expect(parseProxyStatus({ mode: 'proxy', capable: false, listen: '', system: 'off', backend: 'none' })).toEqual({
            capable: false,
            listen: '',
            system: 'off',
            backend: 'none',
        });
    });

    it('claims nothing for what it does not know', () => {
        expect(parseProxyStatus(null)).toBeUndefined();
        expect(parseProxyStatus({})).toBeUndefined();
        expect(parseProxyStatus({ mode: 'tun', system: 'set' })).toBeUndefined();
        expect(parseProxyStatus({ mode: 'proxy', system: 'maybe' })).toBeUndefined();
        // Never an address that is not loopback.
        expect(parseProxyStatus({ mode: 'proxy', system: 'set', listen: '0.0.0.0:23456' })?.listen).toBe('');
        expect(parseProxyStatus({ mode: 'proxy', system: 'set', listen: '127.0.0.1:23456', code: 'secret' })?.code).toBeUndefined();
    });
});

describe('the data plane on a desktop', () => {
    it('the stub is none everywhere', () => {
        expect(dataPlaneOf({ data_plane: 'none' }, false)).toBe('none');
        expect(dataPlaneOf({ data_plane: 'none' }, true)).toBe('none');
    });
    it('a desktop engine with proxy mode carries', () => {
        expect(dataPlaneOf({ data_plane: 'singbox', proxy_mode: { capable: true } }, false)).toBe('singbox');
    });
    it('a desktop engine without proxy mode cannot', () => {
        expect(dataPlaneOf({ data_plane: 'singbox', proxy_mode: { capable: false } }, false)).toBe('none');
    });
    it('Android is never judged by proxy mode, and an older engine is not accused', () => {
        expect(dataPlaneOf({ data_plane: 'singbox', proxy_mode: { capable: false } }, true)).toBe('singbox');
        expect(dataPlaneOf({ data_plane: 'singbox' }, false)).toBe('singbox');
        expect(dataPlaneOf({}, false)).toBeUndefined();
    });
});

describe('what the page shows', () => {
    const conn = (over: Partial<ConnectionSummary>): ConnectionSummary =>
        ({ state: 'connected', mode: 'normal', ...over }) as ConnectionSummary;
    const proxy = { capable: true, listen: '127.0.0.1:23456', backend: 'none' as const };

    it('the address while connected on a desktop', () => {
        expect(proxyAddress(conn({ proxy: { ...proxy, system: 'set' } }), false)).toBe('127.0.0.1:23456');
        expect(proxyAddress(conn({ proxy: { ...proxy, system: 'set' } }), true)).toBeUndefined();
        expect(proxyAddress(conn({ state: 'connecting', proxy: { ...proxy, system: 'set' } }), false)).toBeUndefined();
        expect(proxyAddress(conn({}), false)).toBeUndefined();
    });

    it('the notice only when the system proxy could not be set', () => {
        expect(proxyNotSet(conn({ proxy: { ...proxy, system: 'not_set', code: 'no_backend' } }), false)).toBe(true);
        for (const system of ['set', 'held', 'off'] as const) {
            expect(proxyNotSet(conn({ proxy: { ...proxy, system } }), false)).toBe(false);
        }
    });

    it('splits a line around the address', () => {
        expect(aroundAddress('Set the proxy by hand: {address}')).toEqual(['Set the proxy by hand: ', '']);
        expect(aroundAddress('a {address} b')).toEqual(['a ', ' b']);
        expect(aroundAddress('none')).toEqual(['none', '']);
    });
});
