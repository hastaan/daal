//go:build !nofieldtest

// Package fieldtest is test mode on a TEST phone (specs/field-test-v1.md):
// the recorder (durable rings in secrets_kv), the outbox of sealed report
// bundles, the triggers and caps of §4, the bundle builder (§3) and the
// lifecycle of the uploader (upload.go, §5).
//
// Every file of this package except off.go is built only WITHOUT the
// `nofieldtest` tag, which is the default of every shipped build (§9):
// a release engine carries none of this code. core/abi drives it
// (fieldtest.go there); nothing here is reached on a phone that is not a
// tester's (§1.1).
//
// Isolation (§3.10): every hook from core/abi returns at once — it
// copies the few fields it needs and hands them to the recorder
// goroutine with a non-blocking send; a full channel drops the item and
// counts it. Every goroutine and hook body runs under recover(): a panic
// turns test mode off for the rest of the process.
package fieldtest

// Compiled says the field test is in this build.
const Compiled = true

// Sentinel is the string a field-test engine carries (in the status
// JSON's "build"), so the release tooling can tell a field-test library
// from a release one (§9). It exists in no other package and nowhere
// under the nofieldtest tag.
const Sentinel = "daal-fieldtest-compiled-v1"
