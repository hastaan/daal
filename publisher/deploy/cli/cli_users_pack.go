// FRP-14 Layer 3b.5: `daal-deploy users-pack-sbpx`.
//
// Wraps an existing signed `.sbp` plaintext in an age-v1 envelope
// addressed to one X25519 recipient (the `daal1…` pubkey). The
// result is a `.sbpx` file with the canonical `DSBP\x00\x01`
// magic prefix.
//
// Tier-1 wrap (FRP-14 Layer 3b.5): the inner `.sbp` is whatever
// the wizard's Step 6 produced — i.e. it still bakes in the
// publisher's *shared* sing-box credentials. The envelope adds
// in-transit confidentiality and binds the file to one recipient
// pubkey; per-recipient credential injection inside the inner
// bundle lands in Tier-2 (sbpx-envelope-v1 §10 / per-recipient-
// credentials-v1 §future).
package cli

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"daal/bundle-go/bundle"
	"daal/bundle-go/envelope"
	"daal/publisher/deploy/profiles"
	"daal/publisher/deploy/relaypack"
)

// runUsersUnpackSbpx (Layer 3d) decrypts a `.sbpx` envelope on
// the recipient side. The recipient X25519 private key is piped
// in on stdin as 64 lowercase hex chars (no trailing newline
// strictly required; we trim).
func runUsersUnpackSbpx(_ context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("users-unpack-sbpx", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "input .sbpx path")
	outPath := fs.String("out", "", "output plaintext .sbp path")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{
		"--in":  *inPath,
		"--out": *outPath,
	}); err != nil {
		return 2
	}

	// Read priv-key hex from stdin (single line). Length is
	// validated below.
	privBuf, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read priv stdin: %v\n", err)
		return 1
	}
	privHex := string(privBuf)
	// Trim whitespace and trailing newline.
	privHex = trimAscii(privHex)
	if len(privHex) != 64 {
		fmt.Fprintf(stderr, "priv-key on stdin must be 64 hex chars (got %d)\n", len(privHex))
		return 2
	}
	rawPriv, err := hex.DecodeString(privHex)
	if err != nil {
		fmt.Fprintf(stderr, "decode priv: %v\n", err)
		return 2
	}
	var priv [32]byte
	copy(priv[:], rawPriv)
	defer zeroBytes(rawPriv)
	defer func() {
		for i := range priv {
			priv[i] = 0
		}
	}()

	ciphertext, err := os.ReadFile(*inPath)
	if err != nil {
		fmt.Fprintf(stderr, "read input: %v\n", err)
		return 1
	}
	if !envelope.SniffMagic(ciphertext) {
		fmt.Fprintf(stderr, "not an .sbpx file (bad magic)\n")
		return 1
	}
	plaintext, err := envelope.Decrypt(ciphertext, priv)
	if err != nil {
		fmt.Fprintf(stderr, "decrypt: %v\n", err)
		return 1
	}
	if err := os.WriteFile(*outPath, plaintext, 0o600); err != nil {
		fmt.Fprintf(stderr, "write output: %v\n", err)
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(map[string]any{
		"plaintext_path": *outPath,
		"plaintext_size": len(plaintext),
		"sbpx_size":      len(ciphertext),
	}); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

func trimAscii(s string) string {
	for len(s) > 0 {
		c := s[len(s)-1]
		if c == '\n' || c == '\r' || c == ' ' || c == '\t' {
			s = s[:len(s)-1]
			continue
		}
		break
	}
	for len(s) > 0 {
		c := s[0]
		if c == '\n' || c == '\r' || c == ' ' || c == '\t' {
			s = s[1:]
			continue
		}
		break
	}
	return s
}

// clientParamsFromCredsFile reads a per-recipient creds JSON (the mgmt
// /users/provision response shape) and maps it to the fields the client
// outbound assembler needs, with `server` supplied separately (the box
// public IP is not part of the creds payload).
//
// recordCoverSNI is the publisher's own OperatorRecord.CoverSNI for this
// relay, or "" when the caller has no record to hand. It exists because
// the two halves of the Wave-2 cover-host change ship on DIFFERENT
// rails, and the gap between them is a silent tier kill:
//
//   - the SNI *selection* lives in daal-deploy, which the publisher
//     rebuilds from source, so it takes effect on the very next
//     provision;
//   - the SNI *echo-back* lives in daal-relay-mgmt, a SHA256+Ed25519
//     pinned artefact (publisher/deploy/cloudinit/artifacts.go) that
//     cloud-init downloads by hash. Until that artefact is rebuilt,
//     re-signed and re-released, every newly provisioned relay serves a
//     per-relay cover host while reporting no `cover_sni` at all.
//
// With only the creds echo to go on, that combination mints packs
// advertising the legacy constant against a box serving a pool host,
// and utls bails on the SNI check BEFORE REALITY auth — the vless
// tier just dies, for every recipient, with no error the publisher can
// see. The record is the publisher's own durable copy of what
// cloud-init actually wrote, so preferring it over the constant closes
// the window without waiting on a release.
//
// Precedence, most authoritative first:
//
//  1. creds.cover_sni — the box read it off its OWN live inbound, so it
//     is right even after /rotate-tls moved it;
//  2. recordCoverSNI — what the publisher wrote into cloud-init;
//  3. "" — ClientConnParams falls back to the legacy constant, which is
//     genuinely what a pre-Wave-2 box serves.
func clientParamsFromCredsFile(path, server, recordCoverSNI string) (relaypack.ClientConnParams, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return relaypack.ClientConnParams{}, err
	}
	var c struct {
		Name             string `json:"name"`
		VLESSUUID        string `json:"vless_uuid"`
		RealityShortID   string `json:"reality_short_id"`
		RealityPublicKey string `json:"reality_public_key"`
		Hy2Password      string `json:"hy2_password"`
		NaivePassword    string `json:"naive_password"`
		WSPath           string `json:"ws_path"`
		TLSCertSHA256    string `json:"tls_cert_sha256"`
		TLSCertPEM       string `json:"tls_cert_pem"`
		// CoverSNI closes the last hop of the Wave-2 cover-host chain
		// (provisioner → cloud-init → box config → /users/provision →
		// here → the pack's tls.server_name). The box reads it off its
		// OWN live vless-in inbound rather than echoing what it was
		// provisioned with, so a relay whose cover host was moved by
		// /rotate-tls after provisioning still mints correct packs.
		// Empty means the box's mgmt binary predates the field — which
		// is NOT the same as "the box serves the legacy constant", see
		// the recordCoverSNI parameter above.
		CoverSNI string `json:"cover_sni"`
		// MuxInbound reports that this box's vless-family inbounds
		// carry a `multiplex` block. Emission of the outbound mux
		// object is gated on it: a mux client against a relay whose
		// inbound has none routes to the literal mux sentinel
		// destination and fails hard (measured on sing-box 1.13.12,
		// curl exit 56, "global multiplex is deprecated"). The reverse
		// is safe — a mux inbound still serves non-mux clients — which
		// is why the box may enable it unilaterally and the client may
		// not.
		MuxInbound bool `json:"mux_inbound"`
		// TUICUUID / TUICPassword arrive only from a relay that really
		// serves tuic (see mgmt.UserCreds). Empty is the normal case
		// and is not an error here — the renderer decides, and it only
		// asks for them when the pack actually carries a tuic route.
		TUICUUID     string `json:"tuic_uuid"`
		TUICPassword string `json:"tuic_password"`
		// SSPassword / SSMethod arrive only from a relay whose mgmt
		// binary creates the ss-in inbound. SSPassword is already the
		// colon-joined "<box iPSK>:<recipient uPSK>" the outbound wants
		// — this side never assembles it. Both empty is the box saying
		// "I do not serve shadowsocks", and the renderer refuses the
		// route rather than minting one that cannot authenticate.
		SSPassword string `json:"ss_password"`
		SSMethod   string `json:"ss_method"`
		// AnyTLSPassword arrives only from a relay whose mgmt binary
		// creates the anytls-in inbound. Empty is the box saying "I do
		// not serve anytls", and the renderer refuses that route rather
		// than minting one that cannot authenticate. No padding-scheme
		// field belongs beside it: anytls negotiates the scheme in
		// band, so the pack never carries it.
		AnyTLSPassword string `json:"anytls_password"`
		// CDNWSPath is the relay door's WebSocket path for the way in
		// through Cloudflare (FrontRecord.OriginPath). Not the box's:
		// the app copies it from the record's cdn_front member, where
		// the front record lives. --cdn-front overrides it.
		CDNWSPath string `json:"cdn_ws_path"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		return relaypack.ClientConnParams{}, fmt.Errorf("parse: %w", err)
	}
	coverSNI := c.CoverSNI
	if coverSNI == "" {
		coverSNI = recordCoverSNI
	}
	// Step 5's payload: only when the box says its inbounds can take it.
	// The policy itself comes from the toolbox profile, so which
	// families get mux and at what stream ceiling stays one editable
	// data file rather than a renderer constant.
	var mux map[string]relaypack.MuxPolicy
	if c.MuxInbound {
		prof, err := profiles.IranDefault()
		if err != nil {
			return relaypack.ClientConnParams{}, fmt.Errorf("load profile: %w", err)
		}
		mux = relaypack.MultiplexFromProfile(prof)
	}
	return relaypack.ClientConnParams{
		Server:           server,
		Name:             c.Name,
		VLESSUUID:        c.VLESSUUID,
		RealityShortID:   c.RealityShortID,
		RealityPublicKey: c.RealityPublicKey,
		Hy2Password:      c.Hy2Password,
		NaivePassword:    c.NaivePassword,
		WSPath:           c.WSPath,
		TLSCertSHA256:    c.TLSCertSHA256,
		TLSCertPEM:       c.TLSCertPEM,
		CoverSNI:         coverSNI,
		Multiplex:        mux,
		TUICUUID:         c.TUICUUID,
		TUICPassword:     c.TUICPassword,
		SSPassword:       c.SSPassword,
		SSMethod:         c.SSMethod,
		AnyTLSPassword:   c.AnyTLSPassword,
		CDNWSPath:        c.CDNWSPath,
	}, nil
}

// cdnPackFlags are the way-in-through-Cloudflare flags of
// users-pack-sbp and users-pack-sbpx.
type cdnPackFlags struct{ front, roots *string }

func addCDNPackFlags(fs *flag.FlagSet) cdnPackFlags {
	return cdnPackFlags{
		front: fs.String("cdn-front", "", "the FrontRecord JSON cdn-provision printed: its origin_path is the door's WebSocket path for the CDN route (else the creds file's cdn_ws_path)"),
		roots: fs.String("cdn-roots-file", "", "PEM bundle of the roots the pack signs for the CDN route (bind-and-sign --cdn-roots-file); default: the roots the app ships"),
	}
}

// apply sets the CDN route's path and roots on p.
func (f cdnPackFlags) apply(p *relaypack.ClientConnParams) error {
	if *f.front != "" {
		front, err := cdnReadRecord(*f.front)
		if err != nil {
			return fmt.Errorf("--cdn-front: %w", err)
		}
		p.CDNWSPath = front.OriginPath
	}
	if *f.roots != "" {
		b, err := os.ReadFile(*f.roots)
		if err != nil {
			return fmt.Errorf("--cdn-roots-file: %w", err)
		}
		p.CDNRootPEMs = []string{string(b)}
	}
	return nil
}

// runUsersPackSbp (shared-.sbp path) rewrites a signed .sbp's per-route
// profiles with real, connectable client outbounds for ONE shared box
// user (e.g. the "r0" identity), producing a plaintext shared .sbp that
// ANY phone can import and connect — no per-recipient envelope, no
// recipient pubkey. This is the default "share with the whole family"
// artifact; users-pack-sbpx is the per-recipient (individually revocable)
// variant. Both drive the same relaypack.RewriteProfilesForRecipient; the
// only difference is this one skips the age envelope.
func runUsersPackSbp(_ context.Context, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("users-pack-sbp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "input .sbp path (Step 6 / bind-and-sign output)")
	outPath := fs.String("out", "", "output shared .sbp path")
	credsFile := fs.String("creds-file", "", "shared creds JSON (mgmt /users/provision shape for the shared user)")
	server := fs.String("server", "", "box public IP/host for the client outbound")
	coverSNI := fs.String("cover-sni", "", "OperatorRecord.cover_sni for this relay; used only when the box's creds payload carries none")
	cdnFlags := addCDNPackFlags(fs)
	helloFlag := addHelloNameFlag(fs)
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	helloName, ok := checkHelloName("users-pack-sbp", *helloFlag, stderr)
	if !ok {
		return 2
	}
	if err := requireAll(stderr, map[string]string{
		"--in":         *inPath,
		"--out":        *outPath,
		"--creds-file": *credsFile,
		"--server":     *server,
	}); err != nil {
		return 2
	}

	plaintext, err := os.ReadFile(*inPath)
	if err != nil {
		fmt.Fprintf(stderr, "read input: %v\n", err)
		return 1
	}
	params, err := clientParamsFromCredsFile(*credsFile, *server, *coverSNI)
	if err != nil {
		fmt.Fprintf(stderr, "creds-file: %v\n", err)
		return 2
	}
	params.HelloName = helloName
	if err := cdnFlags.apply(&params); err != nil {
		fmt.Fprintf(stderr, "users-pack-sbp: %v\n", err)
		return 2
	}
	// The Everyone file is public: it carries the Everyone audience's
	// update secret or none, never a person's (cli_users_pack_secret.go).
	secret, err := updateSecretFromCredsFile(*credsFile)
	if err != nil {
		fmt.Fprintf(stderr, "creds-file: %v\n", err)
		return 2
	}
	if secret != nil && secret.Audience != bundle.AudienceEveryone {
		fmt.Fprintf(stderr, "users-pack-sbp: %v\n", errEveryoneFileSecret)
		return 2
	}
	// Nor where a person's phone reads its notes (cli_users_pack_carriers.go).
	if carriers, err := updateCarriersFromCredsFile(*credsFile); err != nil {
		fmt.Fprintf(stderr, "creds-file: %v\n", err)
		return 2
	} else if carriers != nil {
		fmt.Fprintf(stderr, "users-pack-sbp: %v\n", errEveryoneFileCarriers)
		return 2
	}
	// Nor a tester member (cli_users_pack_fieldtest.go), well formed or
	// not. The rewrite below drops one already in the input.
	if ft, err := credsCarryFieldTest(*credsFile); err != nil {
		fmt.Fprintf(stderr, "creds-file: %v\n", err)
		return 2
	} else if ft {
		fmt.Fprintf(stderr, "users-pack-sbp: %v\n", errEveryoneFileFieldTest)
		return 2
	}
	// Degrades per route and fails only when NOTHING renders. A route
	// whose credential the relay did not report is dropped from the
	// usable set and reported here; the tiers that do work still ship.
	// The old behaviour — first error kills the pack — meant a stale
	// daal-relay-mgmt artifact pin cost the recipient every family,
	// including the four that were fine.
	rewritten, skipped, err := relaypack.RewriteProfilesForRecipientWithSecret(plaintext, params, secret)
	if err != nil {
		fmt.Fprintf(stderr, "rewrite profiles: %v\n", err)
		return 1
	}
	warnSkippedRoutes(stderr, skipped)
	if err := os.WriteFile(*outPath, rewritten, 0o644); err != nil {
		fmt.Fprintf(stderr, "write output: %v\n", err)
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(map[string]any{
		"sbp_path": *outPath,
		"sbp_size": len(rewritten),
		"shared":   true,
		// Whether the file carries an update secret; never its value.
		"update_secret": secret != nil,
		// The Everyone file never carries the carriers member.
		"update_carriers": false,
		// Nor a tester member.
		"field_test": false,
		// Always present (possibly empty) so a caller that reads it
		// cannot mistake "no field" for "nothing was dropped".
		"skipped_families": skippedFamilyNames(skipped),
	}); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

func runUsersPackSbpx(_ context.Context, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("users-pack-sbpx", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "input .sbp path (Step 6 output)")
	pubHex := fs.String("recipient-pub-hex", "", "recipient X25519 pubkey (64 lowercase hex chars)")
	outPath := fs.String("out", "", "output .sbpx path")
	// FRP-14 Tier-2: when both --creds-file and --server are given, the
	// inner .sbp's per-route profiles are rewritten with real client
	// sing-box outbounds for THIS recipient before enveloping. Omitting
	// them preserves the Tier-1 behaviour (envelope the .sbp unchanged).
	credsFile := fs.String("creds-file", "", "per-recipient creds JSON (mgmt /users/provision shape); enables Tier-2 profile rewrite")
	server := fs.String("server", "", "box public IP/host for the client outbound (required with --creds-file)")
	coverSNI := fs.String("cover-sni", "", "OperatorRecord.cover_sni for this relay; used only when the box's creds payload carries none")
	cdnFlags := addCDNPackFlags(fs)
	helloFlag := addHelloNameFlag(fs)
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	helloName, ok := checkHelloName("users-pack-sbpx", *helloFlag, stderr)
	if !ok {
		return 2
	}
	if err := requireAll(stderr, map[string]string{
		"--in":                *inPath,
		"--recipient-pub-hex": *pubHex,
		"--out":               *outPath,
	}); err != nil {
		return 2
	}
	if len(*pubHex) != 64 {
		fmt.Fprintf(stderr, "recipient-pub-hex must be 64 hex chars (got %d)\n", len(*pubHex))
		return 2
	}
	raw, err := hex.DecodeString(*pubHex)
	if err != nil {
		fmt.Fprintf(stderr, "decode pubkey: %v\n", err)
		return 2
	}
	if len(raw) != 32 {
		fmt.Fprintf(stderr, "decoded pubkey is %d bytes, want 32\n", len(raw))
		return 2
	}
	var pub [32]byte
	copy(pub[:], raw)

	plaintext, err := os.ReadFile(*inPath)
	if err != nil {
		fmt.Fprintf(stderr, "read input: %v\n", err)
		return 1
	}

	// FRP-14 Tier-2: rewrite the inner .sbp's profiles with real client
	// outbounds for this recipient before enveloping. Fails closed if a
	// route can't be made connectable — a pack must not ship a dead route.
	skippedFamilies := []string{}
	hasSecret, hasCarriers, hasFieldTest := false, false, false
	if *credsFile != "" {
		if *server == "" {
			fmt.Fprintln(stderr, "--server is required with --creds-file")
			return 2
		}
		params, err := clientParamsFromCredsFile(*credsFile, *server, *coverSNI)
		if err != nil {
			fmt.Fprintf(stderr, "creds-file: %v\n", err)
			return 2
		}
		params.HelloName = helloName
		if err := cdnFlags.apply(&params); err != nil {
			fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", err)
			return 2
		}
		// The person's audience secret, sealed with the rest of the
		// archive to this recipient below (cli_users_pack_secret.go).
		secret, err := updateSecretFromCredsFile(*credsFile)
		if err != nil {
			fmt.Fprintf(stderr, "creds-file: %v\n", err)
			return 2
		}
		hasSecret = secret != nil
		// Where the person's phone reads update notes, sealed with the
		// secret (cli_users_pack_carriers.go).
		carriers, err := updateCarriersFromCredsFile(*credsFile)
		if err != nil {
			fmt.Fprintf(stderr, "creds-file: %v\n", err)
			return 2
		}
		if carriers != nil && !secret.Wraps() {
			fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", errCarriersNeedSecret)
			return 2
		}
		hasCarriers = carriers != nil
		// The tester member, sealed with the rest to this person
		// (cli_users_pack_fieldtest.go).
		member, err := fieldTestMemberFromCredsFile(*credsFile, packNow())
		if err != nil {
			fmt.Fprintf(stderr, "creds-file: %v\n", err)
			return 2
		}
		if member != nil && !secret.Wraps() {
			fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", errFieldTestNeedsSecret)
			return 2
		}
		hasFieldTest = member != nil
		var skipped []relaypack.SkippedRoute
		plaintext, skipped, err = relaypack.RewriteProfilesForRecipientWithFieldTest(plaintext, params, secret, carriers, member)
		if err != nil {
			fmt.Fprintf(stderr, "rewrite profiles: %v\n", err)
			return 1
		}
		warnSkippedRoutes(stderr, skipped)
		skippedFamilies = skippedFamilyNames(skipped)
	} else if archiveHasUpdateSecret(plaintext) {
		fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", errInputCarriesSecret)
		return 2
	} else if archiveHasMember(plaintext, bundle.UpdateCarriersPath) {
		fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", errInputCarriesCarriers)
		return 2
	} else if archiveHasMember(plaintext, bundle.FieldTestMemberPath) {
		fmt.Fprintf(stderr, "users-pack-sbpx: %v\n", errInputCarriesFieldTest)
		return 2
	}

	if len(plaintext) > envelope.MaxCiphertextBytes {
		fmt.Fprintf(stderr, "input .sbp is %d bytes; max %d\n",
			len(plaintext), envelope.MaxCiphertextBytes)
		return 1
	}

	wrapped, err := envelope.EncryptForRecipient(plaintext, pub)
	if err != nil {
		fmt.Fprintf(stderr, "encrypt: %v\n", err)
		return 1
	}
	// 0600 — the file may briefly live in shared staging on
	// platforms that don't restrict app-private dirs by default.
	if err := os.WriteFile(*outPath, wrapped, 0o600); err != nil {
		fmt.Fprintf(stderr, "write output: %v\n", err)
		return 1
	}

	if err := json.NewEncoder(stdout).Encode(map[string]any{
		"sbpx_path":      *outPath,
		"plaintext_size": len(plaintext),
		"sbpx_size":      len(wrapped),
		// See runUsersPackSbp: always present, possibly empty.
		"skipped_families": skippedFamilies,
		// Whether the file carries an update secret; never its value.
		"update_secret": hasSecret,
		// Whether it carries the carriers member; never its value.
		"update_carriers": hasCarriers,
		// Whether it carries a tester member; never its value.
		"field_test": hasFieldTest,
	}); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

// warnSkippedRoutes prints every route the rewrite could not make
// connectable. It goes to STDERR, not stdout: stdout is the JSON the
// wizard parses, and a warning that changes the shape of that object
// would be a different kind of breakage.
//
// This is the operator's only notice that the pack they are about to
// hand somebody is one or more tiers smaller than the manifest lists.
// Silence here would recreate, one layer up, exactly the silent-shrink
// failure the per-route degradation was introduced to avoid.
func warnSkippedRoutes(stderr io.Writer, skipped []relaypack.SkippedRoute) {
	for _, s := range skipped {
		fmt.Fprintf(stderr,
			"warning: route %s (%s) is NOT connectable in this pack and was dropped: %s\n",
			s.RouteID, s.Family, s.Reason)
	}
}

// skippedFamilyNames returns the deduplicated family names, in first-seen
// order, for the machine-readable half of the same notice.
func skippedFamilyNames(skipped []relaypack.SkippedRoute) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range skipped {
		if seen[s.Family] {
			continue
		}
		seen[s.Family] = true
		out = append(out, s.Family)
	}
	return out
}
