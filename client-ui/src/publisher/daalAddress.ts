// A person's Daal address ("daal1…"), checked here with the same rules
// as the Rust codec (client-shell/tauri/daal-recipient-addr) and the Go
// one (core/recipient/address): 63 characters, the "daal" prefix, the
// bech32m alphabet and checksum, and zero padding bits. A mistyped
// address is therefore caught under the field, before anything is sent.
// Golden vectors: specs/test-vectors/recipient-address-v1/golden.json.

/** An address as pasted from a chat: spaces, line breaks and capitals
 *  gone (D-13). The address is shown grouped ("daal1 qm3n 8v2k …"), so a
 *  copy of what the person sees has spaces in it. */
export function normalizeDaalAddress(s: string): string {
    return s.replace(/\s+/g, '').toLowerCase();
}

const ADDRESS_LEN = 63;
const HRP = 'daal';
const CHARSET = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
const BECH32M_CONST = 0x2bc830a3;
const GEN = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];

function polymod(values: number[]): number {
    let chk = 1;
    for (const v of values) {
        const b = chk >>> 25;
        chk = (((chk & 0x1ffffff) << 5) ^ v) >>> 0;
        for (let i = 0; i < 5; i++) {
            if ((b >>> i) & 1) chk = (chk ^ GEN[i]) >>> 0;
        }
    }
    return chk;
}

/** True when `s` (after normalizeDaalAddress) decodes as a Daal
 *  address: the same answer the wizard's decode gives. */
export function isDaalAddress(s: string): boolean {
    const a = normalizeDaalAddress(s);
    if (a.length !== ADDRESS_LEN || !a.startsWith(HRP + '1')) return false;
    const data: number[] = [];
    for (const c of a.slice(HRP.length + 1)) {
        const v = CHARSET.indexOf(c);
        if (v < 0) return false;
        data.push(v);
    }
    const values: number[] = [];
    for (let i = 0; i < HRP.length; i++) values.push(HRP.charCodeAt(i) >> 5);
    values.push(0);
    for (let i = 0; i < HRP.length; i++) values.push(HRP.charCodeAt(i) & 31);
    if (polymod(values.concat(data)) !== BECH32M_CONST) return false;
    // 52 payload groups hold 260 bits for 256: the last 4 must be zero.
    return (data[51] & 0x0f) === 0;
}
