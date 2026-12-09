# Fingerprint Rendering v1

## Status

The rule below is fixed (wave 2, 2026-12-05).

**Word lists: CANDIDATE.** Both 2048-word lists are candidates and may
still change. No build for a family may carry them until the owner has
approved them. The one place that says so is
`bundle/go/publisher/wordlists/STATUS` (line 1, `candidate`). See "Word
lists" below.

## Purpose

Publisher fingerprints must be memorable, voice-relayable, and visually comparable. The user should not need to compare a 64-character hex string during normal import.

## Source Fingerprint

The source fingerprint is:

```text
SHA-256(ed25519_public_key_32_bytes)
```

## Renderings

### Four check words (English and Persian)

1. Take the first 44 bits of the fingerprint, most significant bit of
   byte 0 first.
2. Cut them into four 11-bit numbers, n0 to n3, each 0 to 2047:

   ```text
   n0 = b0 << 3          | b1 >> 5
   n1 = (b1 & 0x1f) << 6 | b2 >> 2
   n2 = (b2 & 0x03) << 9 | b3 << 1 | b4 >> 7
   n3 = (b4 & 0x7f) << 4 | b5 >> 4
   ```

3. Word i is line n_i of the list (line 1 of the file is number 0).
4. English and Persian use the same four numbers, so both rows name the
   same key bits. A person may check either row.

The four words carry 44 bits. Finding another key with the same four
words takes about 2^44 key tries.

How the words are joined is up to the screen: the engine and bundle-rs
join with "-", the publisher's wizard with one space. Screens split on
either, so the words are what counts.

Implementations, all tested against the same vectors:

- Go (the engine, the family's trust screen, the publisher helper):
  `bundle.CheckWordIndexes` and `bundle.RenderFingerprint` in
  `bundle/go/bundle/fingerprint.go`, with the lists from
  `publisher.DefaultWordlists` (`bundle/go/publisher/checkwords.go`).
- Rust: `client-shell/tauri/bundle-rs/src/checkwords.rs`. bundle-rs uses it
  for the desktop preview (`render_fingerprint_with_check_words`); the
  publisher wizard compiles the same file
  (`daal-wizard/src/publisher_key.rs`, `render_fingerprint` and
  `fingerprint_for_pub_hex`).

Test vectors: `specs/test-vectors/fingerprints/check-words-v1.json`,
written by the Go side and read by both. A change on one side alone
fails a test.

### Word lists

- `bundle/go/publisher/wordlists/en-2048.txt` (English) and
  `fa-2048.txt` (Persian) are the source. `client-shell/tauri/bundle-rs/wordlists/`
  holds byte-equal copies; tests on both sides fail when they differ.
- Format: UTF-8 (NFC), no byte order mark, one word per line, each line
  ending in "\n", exactly 2048 distinct words, no space, no hyphen, no
  half space (U+200C). Words are two to seven letters.
- A list that breaks the format gives no words at all, never words from
  a shorter list.
- The SHA-256 of each list is pinned in `bundle/go/publisher/checkwords_test.go`
  and `client-shell/tauri/bundle-rs/tests/check_words.rs`.
- **Status: CANDIDATE.** The English list was written and read in wave 2.
  Its second reader put in many plural, -ing and -ed forms; whether they
  stay, and whether some less familiar words go, is for the owner. No
  person has heard any pair said aloud, in either list: the sound checks
  use machine-made readings and a language model judged the kept pairs.
  The checks (`en-check.py`, `check.py`), the judged pairs
  (`en-ear-ok.txt`, `ear-ok.txt`) and the rules (`RULES.md`) are kept in
  `bundle/go/publisher/wordlists/tools/`, so a revised list can be checked
  again from a clone.
  The Persian list was read twice by Fable and not yet by the owner; it
  needs a native reader's approval. When the owner approves both, line 1
  of `STATUS` becomes `approved <date> en=<sha256> fa=<sha256>` (the test
  checks that the approval names the lists in the tree). From the first
  family install on, the lists never change: a changed list shows other
  words for the same key on phones that already have the app.
- A release check for a family build must refuse while line 1 of `STATUS`
  is `candidate`.

### Phones that showed the old words

Before wave 2 every list had 16 words, and the publisher's wizard used a
different rule from the engine, so its words never matched the family's
phone. Only the two test phones ever showed those words; no family has a
file.

Answer: the words change once, with the first build that carries the
2048-word lists. Nothing is migrated and nothing is stored: the words are
worked out from the key each time a screen shows them, so a phone that
updates shows the new words for the same key at once, and the key itself
does not change. The release notes of that build say: "The four check
words are new. The same key now shows other words, on the publisher's
phone and on the family's phone alike. Compare them again once." After
the lists are approved and a family has installed, the words never change
again.

### Visual Checksum

Render a deterministic 5×5 visual checksum from fingerprint bits.

Constraints:

- deterministic,
- fixed palette,
- distinguishable under common color-vision deficiencies,
- suitable for low-end phone screens,
- no network access.

### Full Hex

Full hex is available only in details.

## Security Notes

- Fingerprints help humans confirm publisher identity.
- Fingerprints do not prove route safety or reachability.
- Network success must not change publisher trust.
- Four words carry 44 bits: enough against a swapped file made in
  advance, not a replacement for the full hex when a person has reason to
  doubt.
