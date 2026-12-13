# Sealed Report v1

## Status

Built 2026-11-20 (`bundle/go/envelope/report.go`,
`bundle/go/fieldreport`). Used by the network test
(`specs/field-probe-v2.md`).

## Wire format

```
D S B R 0x00 0x01  ‖  age v1 stream (one X25519 recipient)
```

The age layer is the one `.sbpx` uses (`specs/sbpx-envelope-v1.md`); only
the magic differs, so the pack importer refuses a report
(`envelope.Decrypt` → `ErrBadMagic`) and the report opener refuses a pack
(`envelope.DecryptReport` → `ErrNotReport`). Cap: 1 MiB.

## Plaintext

The schema-v2 report JSON (`specs/field-probe-v2.md`), validated before
sealing, then padded with spaces to the next multiple of 16 KiB, so the
file size says nothing about what was found. JSON allows trailing
whitespace; the opener trims it before its strict parse.

## Field-test bundle plaintext (wave 13)

Added 2026-12-13 (`specs/field-test-v1.md` §3.8;
`bundle/go/fieldtestreport`). The same wire format and the same age layer
also carry a field-test report bundle (`"kind": "daal-fieldtest-v1"`),
told apart by the FIRST plaintext byte: a v2 report starts with `{`, a
bundle with the frame magic `0x00`:

```
0x00 'D' 'F' 'T'  ‖  be32(L)  ‖  gzip(bundle JSON) (L bytes)  ‖  0x00 padding
```

- Padding: zero bytes up to the next multiple of 4 KiB (full bundle) or
  1 KiB (short bundle, the armored form). The opener refuses a frame
  whose length is not a multiple of 1 KiB, whose `L` is 0 or runs past
  the end, whose padding is not all zero, whose gzip stream is followed
  by more data inside `L`, or which is not one gzip member.
- Caps: the bundle JSON ≤ 2 MiB (64 KiB short) before gzip; gunzip on
  open is bounded at 2 MiB (a gzip bomb is refused, never inflated
  further); the sealed file ≤ 256 KiB (the armor carries at most
  4 × 2,176 bytes after the magic). The 1 MiB cap above still bounds
  every sealed file.
- The JSON is parsed strictly (exact member sets, no duplicate keys, no
  null where the schema has an array) and validated
  (`fieldtestreport.(*Bundle).Validate`: schema, secret shapes, addresses
  outside the named fields, a deny set) on the phone before sealing and
  on the Publisher after opening (with an empty deny set).
- Recipient: the publisher's FIELD-TEST report key
  (`daal.fieldtest.report.key`), an ordinary report key; its address is
  the signed `_field_test.report_to` (`specs/relaypack-v1.md`).
- `fieldtestreport.Open` returns the v2 report or the bundle. An opener
  from before wave 13 refuses a bundle (its strict v2 parse fails:
  `E_REPORT_NOT_OURS`).
- For delivery the sealed file is split into parts of at most 32 KiB
  (≤ 8; `fieldtestreport.SplitParts`), or written as armored text
  (`fieldtestreport.Armor`, `specs/field-test-v1.md` §8).

## Key

The recipient is the publisher's **report key**, an X25519 key made only
for this (`envelope.NewReportKey`; `daal-deploy report-keygen`). Its
public half is written as a `daal1…` address (the
`specs/recipient-address-v1.md` codec; `fieldreport.EncodeAddress` is a
byte-for-byte copy pinned to the same golden vectors) and carried in the
Test relay routes' `family_specific_config._report_to`. It is not the
publisher's signing key and is not derived from it: the key separation
`recipient-address-v1.md` states is kept.

## File name

`net-<8 random [a-z0-9]>.dat`: no app name, no date.

## Trust

age gives confidentiality and integrity against anyone without the report
key. It gives **no sender authentication**: anyone who has the report
address can make a file that opens. The opener parses strictly (unknown
fields, enums outside the schema, a `variant` with a dot or colon are all
refused) and treats every report as untrusted input, as v1 already says.
