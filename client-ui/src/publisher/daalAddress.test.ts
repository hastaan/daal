/// <reference types="vite/client" />
import { describe, expect, it } from 'vitest';
// The golden vectors shared with the Rust and Go codecs, read from disk.
// The UI package carries no Node typings.
// @ts-expect-error node built-in, untyped here
import { readFileSync } from 'node:fs';
// @ts-expect-error node built-in, untyped here
import { fileURLToPath } from 'node:url';
import { isDaalAddress, normalizeDaalAddress } from './daalAddress';

const golden: { pub_hex: string; address: string }[] = JSON.parse(
    readFileSync(
        fileURLToPath(new URL('../../../specs/test-vectors/recipient-address-v1/golden.json', import.meta.url)),
        'utf8',
    ),
);

const CHARSET = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
const GEN = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];

/** An independent bech32m checksum, to build addresses the codec must
 *  refuse for some other reason than the checksum. */
function withChecksum(data: number[]): string {
    const values = [3, 3, 3, 3, 0, 4, 1, 1, 12].concat(data, [0, 0, 0, 0, 0, 0]); // "daal" expanded
    let chk = 1;
    for (const v of values) {
        const b = chk >>> 25;
        chk = (((chk & 0x1ffffff) << 5) ^ v) >>> 0;
        for (let i = 0; i < 5; i++) if ((b >>> i) & 1) chk = (chk ^ GEN[i]) >>> 0;
    }
    const m = (chk ^ 0x2bc830a3) >>> 0;
    const sum = [0, 1, 2, 3, 4, 5].map((i) => (m >>> (5 * (5 - i))) & 31);
    return 'daal1' + data.concat(sum).map((d) => CHARSET[d]).join('');
}

const group = (a: string): string => 'daal1 ' + (a.slice(5).match(/.{1,4}/g) ?? []).join(' ');

describe('a Daal address is checked like the Rust codec', () => {
    it('loads every golden vector', () => {
        expect(golden.length).toBeGreaterThan(10);
    });

    it('accepts every golden address, as pasted or grouped, capitalised or split', () => {
        for (const { address } of golden) {
            expect(isDaalAddress(address)).toBe(true);
            expect(isDaalAddress(group(address))).toBe(true);
            expect(isDaalAddress(address.toUpperCase())).toBe(true);
            const g = group(address);
            expect(isDaalAddress(g.slice(0, 30) + '\n' + g.slice(30))).toBe(true);
            expect(normalizeDaalAddress(group(address).toUpperCase())).toBe(address);
        }
    });

    it('the checksum helper above agrees with the golden vectors', () => {
        for (const { address } of golden) {
            const data = [...address.slice(5, 57)].map((c) => CHARSET.indexOf(c));
            expect(withChecksum(data)).toBe(address);
        }
    });

    it('refuses a dropped or an added character (the wave 11 walk)', () => {
        for (const { address } of golden) {
            for (const i of [5, 20, 40, 62]) {
                expect(isDaalAddress(address.slice(0, i) + address.slice(i + 1))).toBe(false);
            }
            expect(isDaalAddress(address + 'q')).toBe(false);
            expect(isDaalAddress(address.slice(0, 30) + 'q' + address.slice(30))).toBe(false);
        }
    });

    it('refuses one changed character (checksum)', () => {
        for (const { address } of golden) {
            for (const i of [5, 31, 62]) {
                const c = address[i] === 'q' ? 'p' : 'q';
                expect(isDaalAddress(address.slice(0, i) + c + address.slice(i + 1))).toBe(false);
            }
        }
    });

    it('refuses a wrong prefix', () => {
        const a = golden[3].address;
        expect(isDaalAddress('dal1' + a.slice(5))).toBe(false);
        expect(isDaalAddress('daxl1' + a.slice(5))).toBe(false);
        expect(isDaalAddress('daal' + a.slice(5) + 'q')).toBe(false);
    });

    it('refuses a character outside the bech32 alphabet', () => {
        const a = golden[3].address;
        for (const c of ['b', 'i', 'o', '1', '-']) {
            expect(isDaalAddress(a.slice(0, 20) + c + a.slice(21))).toBe(false);
        }
    });

    it('refuses non-zero padding bits even with a good checksum', () => {
        const data = [...golden[0].address.slice(5, 57)].map((c) => CHARSET.indexOf(c));
        data[51] = data[51] | 1;
        const bad = withChecksum(data);
        expect(bad.length).toBe(63);
        expect(isDaalAddress(bad)).toBe(false);
    });

    it('refuses empty and plain text', () => {
        expect(isDaalAddress('')).toBe(false);
        expect(isDaalAddress('   ')).toBe(false);
        expect(isDaalAddress('hello there')).toBe(false);
        expect(isDaalAddress('daal1 short')).toBe(false);
    });
});
