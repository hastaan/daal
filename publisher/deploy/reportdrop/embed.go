// Package reportdrop is the publisher's side of the report inbox
// (specs/field-test-v1.md §7): an Apps Script web app (Drop.gs) on a
// Google account of its own, where test phones post sealed field-test
// reports in parts, and from where the publisher's app lists, fetches
// and deletes them.
//
// What lives here:
//
//   - embed.go  the script and its manifest, shipped in the binary, with
//     the drop key put in (Script);
//   - token.go  the drop key, slots, the per-slot upload token (the Go
//     port of the script's token_);
//   - ops.go    the request bodies: a phone's upload and the publisher's
//     authenticated ops (MAC, freshness), the answers, part names;
//   - client.go the one file of this package that talks HTTP: the
//     publisher's calls to the inbox (publisher/deploy/opsec_test.go
//     allows it, and only it).
//
// The drop key never goes into an error, a log line or stdout here,
// except where a verb's output IS the key or the script (report-drop-
// keygen, report-drop-script). A slot's token is a secret of the
// tester's file and is printed by report-drop-slot alone.
package reportdrop

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

//go:embed Drop.gs
var scriptTemplate string

//go:embed appsscript.json
var manifestJSON string

// keyPlaceholder is the text Script replaces with the drop key.
const keyPlaceholder = "__DAAL_DROP_KEY_B64__"

// Script returns Drop.gs with the drop key put in, and the manifest.
// The returned code carries the key: callers must not log it.
func Script(dropKey []byte) (code, manifest string, err error) {
	if len(dropKey) != KeySize {
		return "", "", errors.New("reportdrop: the drop key must be 32 bytes")
	}
	if strings.Count(scriptTemplate, keyPlaceholder) != 1 {
		return "", "", errors.New("reportdrop: the script template has no single key placeholder")
	}
	// Standard base64 has no quote or backslash, so the value cannot
	// change the meaning of the JavaScript string literal it lands in.
	code = strings.Replace(scriptTemplate, keyPlaceholder, base64.StdEncoding.EncodeToString(dropKey), 1)
	return code, manifestJSON, nil
}

// Manifest is appsscript.json as shipped.
func Manifest() string { return manifestJSON }

var keyLineRe = regexp.MustCompile(`(?m)^var DROP_KEY_B64 = '([A-Za-z0-9+/=]+)';$`)

// KeyFromScript reads the drop key back out of a script Script made (a
// fake inbox does this with the text that was pasted, so a test proves
// what was deployed). An error when the key line is missing, still the
// placeholder, or not 32 bytes.
func KeyFromScript(code string) ([]byte, error) {
	m := keyLineRe.FindStringSubmatch(code)
	if m == nil {
		return nil, errors.New("reportdrop: the script carries no drop key")
	}
	k, err := base64.StdEncoding.Strict().DecodeString(m[1])
	if err != nil || len(k) != KeySize {
		return nil, errors.New("reportdrop: the script's drop key is not 32 bytes")
	}
	return k, nil
}
