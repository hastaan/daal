package cli

// sign-freshness: sign one freshness document and write it to a file
// (specs/update-ladder-v2.md §6.6). It is the note document's signer:
// local, quick, no upload flags, no connection of any kind.
//
//	daal-deploy sign-freshness
//	    --relay-pack-id ID              required
//	    --current-bundle-sha256 HEX     required
//	    --publisher-pub-hex HEX         required
//	    --root-priv-file F              the key: this,
//	    --subkey-priv-file F            or these two together
//	    --subkey-cert-file F
//	    --pack-file F                   required: the pack the document names
//	    --out-file F                    required: the signed document, exact bytes
//	    --sequence N                    required, above zero (no clock default)
//	    --min-sequence N                optional: refuse unless sequence is above it
//	    --supersedes ID                 optional, repeatable
//	    --mirror provider=https://url   optional, repeatable; none, or a set that meets the floor
//	    --current-signed-url URL        optional: absent means a notes-only document
//	    --ttl-hours H                   optional: default 360, from 1 to 384
//	    --now-unix T                    optional: the signing time; 0 or absent means the clock
//
// Stdout is one JSON object on one line; members in this order:
//
//	{"ok":true,"verb":"sign-freshness","relay_pack_id":"..","sequence":N,
//	 "last_modified":"..","not_after":"..","notes_only":true|false,
//	 "pack_inline":true|false,"doc_bytes":2048,"pack_bytes":N,"pack_max":N,
//	 "signed_doc_path":".."}
//	{"ok":false,"verb":"sign-freshness","code":"<code>"}
//	{"ok":false,"verb":"sign-freshness","code":"pack_too_big","pack_bytes":N,"pack_max":N}
//	{"ok":false,"verb":"sign-freshness","code":"seq_behind","min_sequence":N}
//
// Codes and exit statuses: ok 0; io 1; bad_input 2; pack_too_big 3;
// pack_mismatch 4; seq_behind 6. No key, file content or path other
// than signed_doc_path is printed, on stdout or stderr.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"daal/publisher/deploy/freshness"
	"daal/publisher/deploy/freshness/backends/appsscript"
)

const signFreshnessVerb = "sign-freshness"

const (
	exitSignIO           = 1
	exitSignBadInput     = 2
	exitSignPackTooBig   = 3
	exitSignPackMismatch = 4
	exitSignSeqBehind    = 6
)

// signFreshnessOK is the success answer. The member order is the
// contract (§6.6) and is pinned byte for byte by the shared vector.
type signFreshnessOK struct {
	OK            bool   `json:"ok"`
	Verb          string `json:"verb"`
	RelayPackID   string `json:"relay_pack_id"`
	Sequence      uint64 `json:"sequence"`
	LastModified  string `json:"last_modified"`
	NotAfter      string `json:"not_after"`
	NotesOnly     bool   `json:"notes_only"`
	PackInline    bool   `json:"pack_inline"`
	DocBytes      int    `json:"doc_bytes"`
	PackBytes     int    `json:"pack_bytes"`
	PackMax       int    `json:"pack_max"`
	SignedDocPath string `json:"signed_doc_path"`
}

type signFreshnessFail struct {
	OK          bool    `json:"ok"`
	Verb        string  `json:"verb"`
	Code        string  `json:"code"`
	PackBytes   *int    `json:"pack_bytes,omitempty"`
	PackMax     *int    `json:"pack_max,omitempty"`
	MinSequence *uint64 `json:"min_sequence,omitempty"`
}

// writeOneLineJSON writes v as one compact line. HTML escaping is off
// so a value prints as it is.
func writeOneLineJSON(w io.Writer, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return
	}
	_, _ = w.Write(buf.Bytes())
}

func runSignFreshness(args []string, stdout, stderr io.Writer) int {
	fail := func(rc int, code, why string) int {
		if why != "" {
			fmt.Fprintf(stderr, "sign-freshness: %s\n", why)
		}
		writeOneLineJSON(stdout, signFreshnessFail{Verb: signFreshnessVerb, Code: code})
		return rc
	}
	badInput := func(why string) int { return fail(exitSignBadInput, "bad_input", why) }

	fs := flag.NewFlagSet(signFreshnessVerb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	relayPackID := fs.String("relay-pack-id", "", "RelayPack.RelayPackID the document names")
	bundleSHA := fs.String("current-bundle-sha256", "", "SHA-256 hex of the pack")
	pubHex := fs.String("publisher-pub-hex", "", "publisher root public key, hex")
	rootPrivFile := fs.String("root-priv-file", "", "publisher root private key file (64 bytes raw Ed25519)")
	subkeyPrivFile := fs.String("subkey-priv-file", "", "sub-key private key file (64 bytes raw Ed25519)")
	subkeyCertFile := fs.String("subkey-cert-file", "", "sub-key certificate JSON; required with --subkey-priv-file")
	packFile := fs.String("pack-file", "", "the pack the document names")
	outFile := fs.String("out-file", "", "write the signed document here")
	sequence := fs.Uint64("sequence", 0, "the document counter, above zero")
	minSequence := fs.Uint64("min-sequence", 0, "refuse unless --sequence is above this")
	supersedes := commaListFlag(fs, "supersedes", "a relay_pack_id this pack replaces; repeat")
	mirrors := commaListFlag(fs, "mirror", "provider=https://url; repeat; none, or a set that meets the floor")
	signedURL := fs.String("current-signed-url", "", "https address of the pack; absent means a notes-only document")
	ttlHours := fs.Int("ttl-hours", int(freshness.NoteTTL/time.Hour), "life of the document in hours, 1 to 384")
	nowUnix := fs.Int64("now-unix", 0, "signing time; 0 means the clock")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(stderr)
			fs.PrintDefaults()
			return 0
		}
		// The flag package's message can quote a value; say only that
		// the flags were wrong.
		return badInput("a flag is unknown or malformed")
	}
	if fs.NArg() > 0 {
		return badInput("unexpected arguments")
	}
	for name, v := range map[string]string{
		"--relay-pack-id": *relayPackID, "--current-bundle-sha256": *bundleSHA,
		"--publisher-pub-hex": *pubHex, "--pack-file": *packFile, "--out-file": *outFile,
	} {
		if v == "" {
			return badInput(name + " is required")
		}
	}
	if *sequence == 0 {
		return badInput("--sequence is required and above zero")
	}
	useSubkey := *subkeyPrivFile != "" || *subkeyCertFile != ""
	switch {
	case useSubkey && *rootPrivFile != "":
		return badInput("give --root-priv-file or the sub-key pair, not both")
	case useSubkey && (*subkeyPrivFile == "" || *subkeyCertFile == ""):
		return badInput("--subkey-priv-file and --subkey-cert-file go together")
	case !useSubkey && *rootPrivFile == "":
		return badInput("a key is required: --root-priv-file, or --subkey-priv-file with --subkey-cert-file")
	}
	if *ttlHours < 1 || time.Duration(*ttlHours)*time.Hour > freshness.MaxTTL {
		return badInput(fmt.Sprintf("--ttl-hours must be from 1 to %d", int(freshness.MaxTTL/time.Hour)))
	}
	if *nowUnix < 0 {
		return badInput("--now-unix must not be negative")
	}
	wantSHA, err := hex.DecodeString(*bundleSHA)
	if err != nil || len(wantSHA) != sha256.Size {
		return badInput("--current-bundle-sha256 must be 64 hex characters")
	}
	if *minSequence > 0 && *sequence <= *minSequence {
		// A document at or below the caller's last value would be
		// refused by every phone that holds that value.
		fmt.Fprintln(stderr, "sign-freshness: --sequence is not above --min-sequence")
		min := *minSequence
		writeOneLineJSON(stdout, signFreshnessFail{Verb: signFreshnessVerb, Code: "seq_behind", MinSequence: &min})
		return exitSignSeqBehind
	}
	set, err := parseFreshnessMirrors(*mirrors)
	if err != nil {
		return badInput("the --mirror set is malformed or under the floor")
	}

	now := time.Now().UTC()
	if *nowUnix != 0 {
		now = time.Unix(*nowUnix, 0).UTC()
	}
	doc, err := freshness.Build(freshness.BuildOpts{
		RelayPackID:         *relayPackID,
		Supersedes:          *supersedes,
		Sequence:            *sequence,
		CurrentBundleSHA256: hex.EncodeToString(wantSHA),
		CurrentSignedURL:    *signedURL,
		PublisherPubHex:     *pubHex,
		Mirrors:             set,
		LastModified:        now,
		TTL:                 time.Duration(*ttlHours) * time.Hour,
	})
	if err != nil {
		return badInput(fmt.Sprintf("the document cannot be built: %v", err))
	}

	pack, err := os.ReadFile(*packFile)
	if err != nil {
		return fail(exitSignIO, "io", "the pack file cannot be read")
	}
	if sum := sha256.Sum256(pack); !bytes.Equal(sum[:], wantSHA) {
		return fail(exitSignPackMismatch, "pack_mismatch", "the pack file is not the one --current-bundle-sha256 names")
	}

	var certJSON []byte
	var priv []byte
	if useSubkey {
		if certJSON, err = os.ReadFile(*subkeyCertFile); err != nil {
			return fail(exitSignIO, "io", "the sub-key certificate cannot be read")
		}
	}

	// The padded size first, so that pack_max is exact; then the fit;
	// then the signature. A notes-only document whose pack does not fit
	// is signed nowhere: a note carrying it could not bring the pack.
	docBytes, err := freshness.SignedSize(doc, certJSON)
	if err != nil {
		return fail(exitSignIO, "io", "the document cannot be sized")
	}
	packMax := freshness.NotePackMax(docBytes)
	fits := len(pack) <= packMax
	if doc.NotesOnly() && !fits {
		n := len(pack)
		writeOneLineJSON(stdout, signFreshnessFail{Verb: signFreshnessVerb, Code: "pack_too_big", PackBytes: &n, PackMax: &packMax})
		return exitSignPackTooBig
	}

	keyFile := *rootPrivFile
	if useSubkey {
		keyFile = *subkeyPrivFile
	}
	if priv, err = os.ReadFile(keyFile); err != nil {
		return fail(exitSignIO, "io", "the key file cannot be read")
	}
	defer zeroBytes(priv)
	if len(priv) != ed25519.PrivateKeySize {
		return badInput("the key file must hold 64 bytes of raw Ed25519")
	}
	var signed []byte
	if useSubkey {
		signed, err = freshness.SignWithSubkey(doc, ed25519.PrivateKey(priv), certJSON)
	} else {
		signed, err = freshness.Sign(doc, ed25519.PrivateKey(priv))
	}
	if err != nil {
		return fail(exitSignIO, "io", "signing failed")
	}
	if len(signed) != docBytes {
		// SignedSize and the signer disagree: pack_max would be wrong.
		return fail(exitSignIO, "io", "the signed document is not the size it was measured at")
	}
	if err := os.WriteFile(*outFile, signed, 0o600); err != nil {
		return fail(exitSignIO, "io", "the signed document cannot be written")
	}
	writeOneLineJSON(stdout, signFreshnessOK{
		OK:            true,
		Verb:          signFreshnessVerb,
		RelayPackID:   doc.RelayPackID,
		Sequence:      doc.Sequence,
		LastModified:  doc.LastModified,
		NotAfter:      doc.NotAfter,
		NotesOnly:     doc.NotesOnly(),
		PackInline:    fits,
		DocBytes:      len(signed),
		PackBytes:     len(pack),
		PackMax:       packMax,
		SignedDocPath: *outFile,
	})
	return 0
}

// docNotesOnly reports whether a signed document names no pack address
// (a missing member counts as empty, §6.1). It reads the member only;
// the document's signature is not this check's business.
func docNotesOnly(doc []byte) bool {
	var d struct {
		CurrentSignedURL string `json:"current_signed_url"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		return false
	}
	return d.CurrentSignedURL == ""
}

// checkNotesOnlyFits stops publish-freshness before any upload when a
// notes-only document cannot travel with its pack (§6.6). Every target
// must be the Google channel (the caller only lets a notes-only
// document get this far then), and its container must carry the pack.
// Returns 0 to go on, or the exit status.
func checkNotesOnlyFits(signed []byte, targets []freshness.Target, stderr io.Writer) int {
	if len(targets) == 0 {
		fmt.Fprintln(stderr, "publish-freshness: a document with no pack address needs the Google update channel and --appsscript-pack-file")
		return 2
	}
	for _, t := range targets {
		be, ok := t.Backend.(*appsscript.Backend)
		if !ok || t.Provider != freshness.ProviderAppsScript {
			fmt.Fprintln(stderr, "publish-freshness: a document with no pack address can go only to the Google update channel")
			return 2
		}
		if _, err := be.Container(signed); err != nil {
			if errors.Is(err, appsscript.ErrPackTooLarge) {
				fmt.Fprintf(stderr, "publish-freshness: pack_too_big pack_bytes=%d pack_max=%d\n", be.PackBytes(), be.PackMax(signed))
				return 3
			}
			fmt.Fprintf(stderr, "publish-freshness: google update channel: %v\n", err)
			return 2
		}
	}
	return 0
}
