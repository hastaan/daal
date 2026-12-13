//go:build nofieldtest

// Package fieldtest is test mode on a test phone (specs/field-test-v1.md).
// This build (the `nofieldtest` tag, the default of every shipped build)
// carries none of it.
package fieldtest

// Compiled says the field test is not in this build.
const Compiled = false
