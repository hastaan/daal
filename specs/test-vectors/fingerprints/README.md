# Fingerprint Test Vectors

`check-words-v1.json` pins the four check words of
specs/fingerprint-rendering-v1.md: for fixed fingerprints and keys
(all zero, all ones, a fingerprint whose first three bytes are zero, chosen
list positions, an RFC 8032 key), the four 11-bit numbers and the English
and Persian words; and one SHA-256 over the words of 10000 generated keys.

- Written by `go run ./cmd/bundle-rs-fixtures -check-words-out
  ../../specs/test-vectors/fingerprints/check-words-v1.json` (from
  `bundle/go`).
- Read by `bundle/go/publisher/checkwords_test.go` (the Go engine),
  `client-shell/tauri/bundle-rs/tests/check_words.rs` (the desktop
  preview) and `client-shell/tauri/daal-wizard/src/publisher_key.rs` (the
  publisher's screens). A change on one side alone fails a test.

The words come from lists that are still candidates
(`bundle/go/publisher/wordlists/STATUS`). Once a family phone has the
lists, this file must never change.

`test-rendering.json` is the older placeholder and pins nothing.
