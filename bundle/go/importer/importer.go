// Package importer is the bundle-side glue between a parsed .sbp and an
// on-device store. It performs the policy decisions described in
// specs/publisher-keys-v1.md (TOFU, rotation, revocation) without knowing
// what the store is — callers wire the State interface to their own
// routestore.
package importer

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"daal/bundle-go/bundle"
	relaypack "daal/bundle-go/relaypackvalidate"
)

// State is the minimal interface the importer needs from a store.
type State interface {
	// LookupPublisher returns the trust level, key status, and rotation
	// chain for fingerprint, or false if not pinned.
	LookupPublisher(fingerprint string) (Pin, bool, error)
	// SaveImport persists a publisher row (creating or updating) and the
	// supplied routes plus their encrypted profile bytes. It must be
	// atomic.
	SaveImport(p PublisherInput, routes []RouteInput) error
	// MarkPublisherRevoked sets the publisher and all its routes to
	// revoked.
	MarkPublisherRevoked(fingerprint, source, reason string, now time.Time) error
	// MarkRouteRevoked sets publisherFP's route with the manifest id
	// manifestRouteID to revoked. A revocation names its signer's
	// routes; another publisher's route with the same number is not
	// touched.
	MarkRouteRevoked(publisherFP, manifestRouteID string) error
}

// Pin is a small projection of routestore's publisher row.
type Pin struct {
	TrustLevel    string
	KeyStatus     string
	DisplayName   string
	RotationChain []string
}

// PublisherInput is what SaveImport receives.
type PublisherInput struct {
	Fingerprint    string
	DisplayName    string
	TrustLevel     string
	KeyStatus      string
	FirstSeen      string // hour-bucketed
	LastSeenBundle string
	RotationChain  []string
	// RotatedFrom is the fingerprint of the publisher this one rotated
	// from, when the file carries a rotation chain the importer verified
	// against a pinned, not revoked, old key; "" otherwise. The store
	// may move that publisher's routes to this one (and only then).
	RotatedFrom string
	// Replace is the card the person chose to put this file in place of
	// (ImportReplacing), nil otherwise. The store does not count that
	// card's live rows as holding the file's relay pack, and removes the
	// card only AFTER the file is saved (core/trust SaveImport).
	Replace *HeldBy
}

// RouteInput carries one route plus its encrypted profile bytes.
type RouteInput struct {
	// RouteID is the key the route is stored under on this device
	// (RouteIDResolver; the manifest id when the State has none).
	RouteID string
	// ManifestRouteID is the route's id in the file.
	ManifestRouteID string
	TransportFamily string
	ScarcityClass   string
	Engine          string
	SourceType      string
	ModesAllowed    []string
	ExpiresAt       string
	ImportedAt      string
	TrustState      string
	Profile         []byte // sing-box outbound JSON; passed through to PutSecret

	// Endpoint is the route's SIGNED endpoint commitment
	// (bundle.Endpoint, as JSON — or, for a CDN-fronted route, its
	// bundle.CDNEndpoint as signed under `_cdn_endpoint`; readers tell
	// them apart with bundle.IsCDNCommitment), or nil for a route that is not part
	// of a RelayPack. The store keeps it beside the profile so the
	// engine can re-check, at set-route, that the outbound it is about
	// to dial still points where the publisher signed — a second gate
	// behind planRoutes, for any path that writes a profile without
	// coming through here.
	Endpoint []byte

	// Standby is the route's signed `_standby` (bundle.Standby, as
	// JSON, exactly as signed), or nil when the route may use none:
	// absent, malformed, a shadowsocks route, a CDN-fronted route. The
	// store keeps it beside the commitment
	// (bundle.StandbyStoreKey(route id)) and REMOVES what it held there
	// when this is nil, together with any accepted standby key
	// (bundle.StandbyKeyStoreKey): a newer commitment without `_standby`
	// must leave no address behind that the publisher may have released.
	// Never on the route row (it can hold an address).
	Standby []byte

	// UpdateSecret is the file's update secret (bundle.UpdateSecret,
	// the archive member bundle.UpdateSecretPath re-marshalled), or nil
	// when the file carries none or a malformed one. Set only on a route
	// with a signed Endpoint. NOT signed and never part of the manifest:
	// it travels in the per-recipient half of the file, beside the
	// profiles. The store keeps it beside the commitment
	// (bundle.UpdateSecretStoreKey) under its audience rule
	// (core/trust saveUpdateSecret); nil leaves what it holds, because a
	// refresh carries only the signed skeleton and an older file has no
	// secret, and neither may cost the phone the one it has.
	UpdateSecret []byte

	// UpdateCarriers is the file's carriers member
	// (bundle.UpdateCarriers, the archive member
	// bundle.UpdateCarriersPath re-marshalled canonically): WHERE the
	// phone reads update notes for this relay. nil when the file carries
	// none or a malformed one. Set only on a route with a signed
	// Endpoint. Not signed, per-recipient like UpdateSecret. The store
	// keeps it at bundle.UpdateCarriersStoreKey; a newer valid member
	// replaces what it holds, nil leaves it (a refresh or an older file
	// must not cost the phone where to look).
	UpdateCarriers []byte

	// FieldTestMember is the file's tester member (bundle.FieldTestMember,
	// the archive member bundle.FieldTestMemberPath re-marshalled
	// canonically; specs/field-test-v1.md §1.2), or nil when the file
	// carries none or a malformed one. Set only on a route with a signed
	// Endpoint, and only from a FILE: a verified refresh passes no
	// members even when the fetched archive carries one. Not signed,
	// per-recipient like UpdateCarriers; it holds the report inbox URL
	// and its upload token, so the store keeps it in secrets_kv at
	// bundle.FieldTestMemberStoreKey (core/trust saveFieldTestMember),
	// NEVER on the route row. nil leaves what the store holds.
	FieldTestMember []byte

	// SignedAt is the signed manifest's bundle.created_at for the
	// manifest Endpoint came from: when the publisher signed the
	// endpoint this route is now held to. The store keeps it beside the
	// commitment, and planRoutes reads it back (DeviceRoute.SignedAt)
	// so a signed skeleton handed over as a file can only move a route
	// FORWARD. Empty exactly when Endpoint is.
	SignedAt string

	// EngineConfig is the part of the route's SIGNED
	// family_specific_config the engine reads at connect time
	// (bundle.EngineFamilyConfig: the pack's `_desync` offer and its
	// `_cover_names`), or "" — always "" for a route with no signed
	// endpoint (a pasted link, a subscription): only a route whose
	// address its publisher signed gets a publisher's word on how its
	// first flight may be changed. The store keeps it on the route's
	// row (RouteRow.FamilySpecificConfigJSON); a refresh rewrites it.
	EngineConfig string

	// RelayPack carries the parsed FRP-2 metadata for this candidate.
	// nil for non-RelayPack routes; legacy callers leave it nil. The
	// concrete State implementation (e.g. core/trust/state.go's
	// StoreAdapter) copies the fields onto the routestore RouteRow.
	RelayPack *RelayPackMeta
}

// RelayPackMeta is the per-candidate projection the importer builds
// when a bundle's `Manifest.RelayPack != nil` and the candidate's
// `_relaypack` sub-object parses cleanly. Bundle-level fields
// (RelayPackID, FreshnessURL, SharedRiskGraphJSON) are denormalised
// onto every candidate so the FRP-3 selector reads them locally
// without a manifest-level join. Per-candidate fields are read from
// `bundle.RelayPackEntry`.
//
// The on-device importer calls
// `relaypackvalidate.Validate(b, ValidateOpts{Phase: CurrentPhase})`
// before building this struct, so callers can rely on:
//   - ExposureMode ∈ {direct_vps, cdn_fronted}  (RP003 still rejects
//     serverless_external; RP007/RP022/RP023 gate every cdn_fronted
//     candidate on the §11.7 hardening attestation)
//   - FamilyClass ∈ {vps-native, vps-possible, external-ecosystem}
//   - ProbingRiskClass ∈ {low, moderate, high}
//   - ModifiersJSON == "" (RP013 hard-rejects non-empty at V1.5/V1.6)
//
// FreshnessURL may now be non-empty: FRP-8 lifted RP021 at V1.6 and
// CurrentPhase is V1.6. FRP-12 lifts non-empty modifiers post-V2. The
// struct shape itself is forward-compatible.
type RelayPackMeta struct {
	ExposureMode     string
	FamilyClass      string
	ProbingRiskClass string
	PublicRiskTags   []string
	OriginRiskTags   []string

	// ModifiersJSON is the canonical-JSON encoding of
	// bundle.RelayPackEntry.Modifiers. Empty string at V1.5/V1.6.
	ModifiersJSON string

	// Bundle-level metadata, denormalised onto every candidate.
	RelayPackID         string
	FreshnessURL        string
	SharedRiskGraphJSON string

	// FreshnessMirrorsJSON is the raw, UNVERIFIED
	// `trust/freshness-mirrors.json` entry from the archive (empty
	// when the pack carries none).
	//
	// It must reach the store, because FreshnessURL above is ONE url —
	// the manifest's legacy scalar slot, which carries a single
	// endpoint on purpose so that clients minted before FRP-8 still
	// read something valid. The other N-1 endpoints exist only in this
	// entry, and a recipient whose one scalar host is blocked is
	// exactly the recipient the other N-1 were added for. Dropping it
	// here leaves them unreadable until a refresh succeeds, i.e. until
	// the blocked host answers — the mechanism would be inert in the
	// only case it exists for.
	//
	// UNVERIFIED is load-bearing: this entry is NOT covered by
	// manifest.sig (see bundle.FreshnessMirrorsPath), so anyone who
	// can hand over a .sbp can rewrite it without breaking the pack.
	// It carries its own publisher signature, and the recipient
	// verifies that signature against the PINNED publisher key before
	// any URL in it is fetched (core/refresh.VerifyMirrorDocument).
	// The importer only ferries the bytes; it must not act on them.
	FreshnessMirrorsJSON string
}

// Verdict is what an Import call returns to the caller.
type VerdictKind int

const (
	VerdictImported          VerdictKind = iota // bundle imported silently
	VerdictTrustPromptNeeded                    // first-seen publisher; UI must confirm
	VerdictRotationAccepted                     // imported via valid rotation chain
	VerdictRejected                             // see Reason
)

// Verdict is the result of Import (or Apply after a trust prompt).
type Verdict struct {
	Kind        VerdictKind
	Fingerprint string
	HexEN       string
	HexFA       string
	BundleID    string
	RouteCount  int
	Reason      string // populated when Kind==VerdictRejected

	// Merged counts routes whose NEW signed endpoint was applied to
	// credentials the device already held (see endpoint_plan.go).
	Merged int
	// Unavailable lists the pack's routes that were NOT stored, and
	// why. They are not routes on this device: nothing can list,
	// select or activate them. Present so the UI can say, in plain
	// words, what the file did not give this person.
	Unavailable []UnavailableRoute

	// HeldBy is set with Reason ReasonPackHeldByOtherCard: the card on
	// this device whose routes hold the file's relay pack.
	HeldBy *HeldBy `json:",omitempty"`
}

// RotationChainDoc mirrors publisher.RotationChain on the wire (canonical
// JSON, signed by the OLD root). Kept here so the importer does not have a
// build-time dep on the publisher CLI package.
//
// The old root's public key is needed to check the signature; the
// fingerprint alone cannot. It comes from old_root_pub_hex (signed with
// the rest, written by publisher.Rotate) or, for a document from before
// that field, from the file's trust/old.pub member (raw 32 bytes). It
// proves itself: its SHA-256 must be old_root_fingerprint_hex.
type RotationChainDoc struct {
	V                     int    `json:"v"`
	Kind                  string `json:"kind"`
	OldRootFingerprintHex string `json:"old_root_fingerprint_hex"`
	OldRootPubHex         string `json:"old_root_pub_hex,omitempty"`
	NewRootPubHex         string `json:"new_root_pub_hex"`
	TransitionStartsAt    string `json:"transition_starts_at"`
	TransitionEndsAt      string `json:"transition_ends_at"`
	SignatureHex          string `json:"signature_hex,omitempty"`
}

// ImportFile reads a .sbp from disk, validates it, and runs the policy
// decisions defined in specs/publisher-keys-v1.md. Wordlists are passed to
// render a human-friendly fingerprint.
func ImportFile(path string, st State, wordlists bundle.Wordlists, now time.Time) (Verdict, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Verdict{Kind: VerdictRejected, Reason: "read error"}, err
	}
	return ImportBytes(body, st, wordlists, now)
}

// ImportBytes is the body-already-loaded variant of ImportFile.
func ImportBytes(body []byte, st State, wordlists bundle.Wordlists, now time.Time) (Verdict, error) {
	return importBytes(body, st, wordlists, now, nil)
}

// ImportReplacing is ImportBytes for a file the person chose to put in
// place of the card that holds its relay pack: the card a
// ReasonPackHeldByOtherCard refusal of this same file named (held), which
// the person confirmed removing.
//
// Every check of ImportBytes runs first, and the card is removed only
// once the file is saved (PublisherInput.Replace): a refusal, an error,
// or another card that still holds the pack leaves it in place. Only a
// file whose signer this device already trusts (pinned, or a verified
// rotation from a pinned key) may replace a card; any other is refused
// as a key that does not match ("publisher_key_changed"), and nothing is
// removed. A label or a pack id is not proof of whose routes those are;
// the person's confirmed choice, for a signer this phone trusts, is.
func ImportReplacing(body []byte, held HeldBy, st State, wordlists bundle.Wordlists, now time.Time) (Verdict, error) {
	return importBytes(body, st, wordlists, now, &held)
}

// trustedForReplace reports whether a pinned signer may put its file in
// place of another card (ImportReplacing): pinned by the person's trust,
// not "once" (trust level unknown), not revoked.
func trustedForReplace(pin Pin) bool {
	return pin.TrustLevel != "revoked" && pin.TrustLevel != "unknown" && pin.KeyStatus != "revoked"
}

// ErrReplaceUntrusted refuses ImportReplacing for a file whose signer
// this device does not trust.
var ErrReplaceUntrusted = errors.New("importer: only a file whose signer this device trusts may replace another card")

func importBytes(body []byte, st State, wordlists bundle.Wordlists, now time.Time, replace *HeldBy) (Verdict, error) {
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return Verdict{Kind: VerdictRejected, Reason: "bundle_corrupted"}, err
	}
	if err := bundle.VerifyBundle(parsed); err != nil {
		return Verdict{Kind: VerdictRejected, Reason: classifyVerifyError(err)}, err
	}

	fp := bundle.PublisherFingerprint(parsed.PublisherPub)
	rendered, _ := bundle.RenderFingerprint(fp, wordlists)
	bucket := hourBucket(now)

	// Pull rotation chain (if present) before deciding.
	rotationChain, rotationErr := readRotationChain(body)
	oldPubMember, _ := readZipFile(body, rotationOldPubPath)

	pin, pinned, err := st.LookupPublisher(fp.Hex)
	if err != nil {
		return Verdict{Kind: VerdictRejected, Reason: "lookup_failed"}, err
	}

	if pinned && pin.TrustLevel == "revoked" {
		return Verdict{Kind: VerdictRejected, Reason: "publisher_revoked",
			Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA}, errors.New("publisher revoked")
	}

	// Endpoint authentication, BEFORE any trust decision. A pack whose
	// outbounds do not match what its publisher signed is refused
	// here, with its own reason, whether or not the publisher is
	// already trusted: asking "do you trust this publisher?" about a
	// file that is provably not what the publisher signed would turn
	// the trust prompt into the attack.
	//
	// The RelayPack validator runs first so a pack that is invalid as
	// a RelayPack keeps reporting its own code (relaypack_RPxxx).
	if verdict, err := validateRelayPackCurrent(parsed, fp, rendered); err != nil {
		return verdict, err
	}
	// A rotation chain, decided before the plan: the routes of the old
	// key may be carried over only when the chain verifies against a
	// pinned, not revoked, old key. Its refusals are reported below,
	// after the plan's, as before.
	var rot rotationCheck
	if !pinned && rotationChain != nil {
		rot = checkRotation(st, *rotationChain, rotationErr, oldPubMember, parsed.PublisherPub, now)
	}
	// Whether this file's signer is one the device already trusts: only
	// such a file may be told which card holds its relay (and so be
	// offered to replace it). For any other signer a held pack is what
	// a copied file looks like, and it keeps the warning that the key
	// does not match.
	// A verified rotation counts only when the key it rotates from is one
	// the device trusts in the same sense: a chain from a key trusted
	// "once" (or whose key is revoked) is that same untrusted signer.
	trusted := (pinned && trustedForReplace(pin)) || (rot.prior != "" && trustedForReplace(rot.oldPin))
	if replace != nil && !trusted {
		return Verdict{Kind: VerdictRejected, Reason: "publisher_key_changed",
			Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA}, ErrReplaceUntrusted
	}
	plan, reason, planErr := planRoutes(parsed, st, fp.Hex, planScope{prior: rot.prior, replace: replace})
	if planErr != nil {
		held := heldBy(planErr)
		if held != nil && !trusted {
			if rot.err != nil {
				return Verdict{Kind: VerdictRejected, Reason: rot.reason}, rot.err
			}
			reason, held = "publisher_key_changed", nil
		}
		return Verdict{Kind: VerdictRejected, Reason: reason,
			Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA, HeldBy: held}, planErr
	}

	switch {
	case pinned:
		// Known, not revoked — silent import.
		return apply(st, parsed, readFileMembers(body), fp, rendered, bucket, pin.TrustLevel, false, planScope{replace: replace})

	case rotationChain != nil:
		// Unknown publisher *but* the bundle ships a rotation chain. We
		// accept only if the OLD root is pinned and the chain verifies.
		if rot.err != nil {
			return Verdict{Kind: VerdictRejected, Reason: rot.reason}, rot.err
		}
		v, err := apply(st, parsed, readFileMembers(body), fp, rendered, bucket, rot.oldPin.TrustLevel, true, planScope{prior: rot.prior, replace: replace})
		if err == nil {
			v.Kind = VerdictRotationAccepted
		}
		return v, err

	default:
		// First-seen publisher. UI must confirm before any persistence.
		// (The RelayPack validator and the endpoint plan have both
		// already passed, above: an invalid or altered pack never
		// reaches the trust prompt.)
		return Verdict{
			Kind:        VerdictTrustPromptNeeded,
			Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA,
			// What the user is about to be asked to trust is the set
			// of routes that would actually be stored.
			BundleID: parsed.Manifest.Bundle.ID, RouteCount: len(plan.routes),
			Unavailable: plan.unavailable,
		}, nil
	}
}

// AcceptTrustPrompt is called by the UI after VerdictTrustPromptNeeded.
// decision: "trust" persists pin as tofu_friend; "once" applies routes
// without persisting a long-term pin (we still write the publisher row but
// at trust_level=unknown so subsequent bundles re-prompt).
func AcceptTrustPrompt(decision string, body []byte, st State, wordlists bundle.Wordlists, now time.Time) (Verdict, error) {
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return Verdict{Kind: VerdictRejected, Reason: "bundle_corrupted"}, err
	}
	if err := bundle.VerifyBundle(parsed); err != nil {
		return Verdict{Kind: VerdictRejected, Reason: classifyVerifyError(err)}, err
	}
	fp := bundle.PublisherFingerprint(parsed.PublisherPub)
	rendered, _ := bundle.RenderFingerprint(fp, wordlists)
	bucket := hourBucket(now)
	// A held pack here is refused as a key that does not match, as
	// ImportBytes refuses it for a signer it does not trust: the trust
	// answer just given is not a reason to offer another card's place.
	untrusted := func(v Verdict, err error) (Verdict, error) {
		if v.Reason == ReasonPackHeldByOtherCard {
			v.Reason, v.HeldBy = "publisher_key_changed", nil
		}
		return v, err
	}
	switch decision {
	case "trust":
		return untrusted(apply(st, parsed, readFileMembers(body), fp, rendered, bucket, "tofu_friend", true, planScope{}))
	case "once":
		return untrusted(apply(st, parsed, readFileMembers(body), fp, rendered, bucket, "unknown", true, planScope{}))
	case "cancel":
		return Verdict{Kind: VerdictRejected, Reason: "user_cancelled",
			Fingerprint: fp.Hex}, nil
	default:
		return Verdict{Kind: VerdictRejected, Reason: "invalid_decision"},
			fmt.Errorf("invalid decision %q", decision)
	}
}

// validateRelayPack enforces RelayPack semantics before either
// trust-prompt display or persistence. It is intentionally called from
// both ImportBytes and applyWithRelayPackPhase: ImportBytes prevents
// invalid first-seen RelayPacks from reaching the trust prompt, while
// the apply path keeps AcceptTrustPrompt defensive if called directly.
func validateRelayPack(parsed *bundle.Bundle, fp bundle.Fingerprint, rendered bundle.RenderedFingerprint, phase relaypack.Phase) (Verdict, error) {
	// FRP-2: RelayPack validation. UNCONDITIONAL — runs even when
	// `Manifest.RelayPack == nil`, because RP001 fires when a route
	// carries `_relaypack` while the bundle slot is absent. Gating
	// on slot presence here would silently bypass RP001.
	//
	// The validator is stateless and pure: given the same (bundle,
	// opts) it always returns the same outcome. Lint warnings
	// (RP019/RP020) are non-blocking; only errors (RP001..RP018/RP021)
	// hard-reject the bundle. The Reason field carries the lint code
	// verbatim ("relaypack_RPxxx") so the FRP-6 UI surface can
	// render it.
	if vrep, vErr := relaypack.Validate(parsed, relaypack.ValidateOpts{
		Phase: phase,
	}); vErr != nil {
		_ = vrep
		var ve *relaypack.ValidationError
		if errors.As(vErr, &ve) {
			return Verdict{Kind: VerdictRejected,
				Reason:      "relaypack_" + string(ve.Code),
				Fingerprint: fp.Hex,
				HexEN:       rendered.EN, HexFA: rendered.FA,
			}, vErr
		}
		return Verdict{Kind: VerdictRejected,
			Reason:      "relaypack_invalid",
			Fingerprint: fp.Hex,
			HexEN:       rendered.EN, HexFA: rendered.FA,
		}, vErr
	}
	return Verdict{}, nil
}

// validateRelayPackCurrent validates at the phase THIS BUILD ships
// (relaypack.CurrentPhase). It used to be pinned to V1.5 while the
// publisher wizard signed at V1.6 — so the primary recipient import
// path rejected, with RP004/RP021, packs the publisher had just
// legitimately produced. The phase now comes from one constant.
func validateRelayPackCurrent(parsed *bundle.Bundle, fp bundle.Fingerprint, rendered bundle.RenderedFingerprint) (Verdict, error) {
	return validateRelayPack(parsed, fp, rendered, relaypack.CurrentPhase)
}

// rotationCheck is checkRotation's verdict on a file's rotation chain.
type rotationCheck struct {
	// prior: the old fingerprint, set only when the chain verified.
	prior  string
	oldPin Pin
	reason string
	err    error
}

// checkRotation decides a rotation chain carried by a file whose
// publisher is not pinned: accepted only if the OLD root is pinned, not
// revoked, and the chain verifies (verifyRotation: signed by the old
// root). oldPubMember is the file's trust/old.pub, nil when absent.
func checkRotation(st State, chain RotationChainDoc, readErr error, oldPubMember, newPub []byte, now time.Time) rotationCheck {
	if readErr != nil {
		return rotationCheck{reason: "publisher_key_changed", err: readErr}
	}
	oldFP := chain.OldRootFingerprintHex
	oldPin, oldPinned, err := st.LookupPublisher(oldFP)
	if err != nil || !oldPinned {
		return rotationCheck{reason: "publisher_key_changed", err: fmt.Errorf("old publisher %s not pinned", oldFP)}
	}
	if oldPin.TrustLevel == "revoked" {
		return rotationCheck{reason: "publisher_revoked", err: errors.New("old publisher revoked")}
	}
	if err := verifyRotation(chain, oldPubMember, newPub, oldFP, now); err != nil {
		return rotationCheck{reason: "publisher_key_changed", err: err}
	}
	return rotationCheck{prior: oldFP, oldPin: oldPin}
}

func apply(st State, parsed *bundle.Bundle, members fileMembers, fp bundle.Fingerprint,
	rendered bundle.RenderedFingerprint, bucket, trustLevel string, firstSeen bool, scope planScope) (Verdict, error) {
	return applyWithRelayPackPhase(st, parsed, members, fp, rendered, bucket, trustLevel, firstSeen, relaypack.CurrentPhase, scope)
}

// applyWithRelayPackPhase persists an import. scope.continuity is true
// only on the freshness path, where a publisher-signed document has
// already said that this pack replaces the one the device holds (and
// scope.governed names that one); scope.prior is set only for a verified
// key rotation. See planRoutes.
//
// members are the file's per-recipient update members (readFileMembers;
// the zero value on the freshness path): they are handed to the store on
// every route with a signed endpoint (RouteInput.UpdateSecret,
// RouteInput.UpdateCarriers).
func applyWithRelayPackPhase(st State, parsed *bundle.Bundle, members fileMembers, fp bundle.Fingerprint,
	rendered bundle.RenderedFingerprint, bucket, trustLevel string, firstSeen bool, phase relaypack.Phase,
	scope planScope) (Verdict, error) {
	if verdict, err := validateRelayPack(parsed, fp, rendered, phase); err != nil {
		return verdict, err
	}
	// Re-planned here rather than passed in: this function is also
	// reached from AcceptTrustPrompt and ApplyVerifiedRefresh, and the
	// gate must hold on every one of them.
	plan, reason, planErr := planRoutes(parsed, st, fp.Hex, scope)
	if planErr != nil {
		return Verdict{Kind: VerdictRejected, Reason: reason,
			Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA, HeldBy: heldBy(planErr)}, planErr
	}

	// The keys this publisher verifiably rotated from: the one this file
	// rotates from (scope.prior) and those kept on its pin from earlier
	// rotations (Pin.RotationChain). Kept on the pin so that a later
	// file of the new key can still revoke an old one.
	var chain []string
	if pin, ok, err := st.LookupPublisher(fp.Hex); err == nil && ok {
		chain = append(chain, pin.RotationChain...)
	}
	if scope.prior != "" && !containsHex(chain, scope.prior) {
		chain = append(chain, scope.prior)
	}
	if chain == nil {
		chain = []string{}
	}

	// In-archive RevocationList: revoke the listed routes/publishers
	// before saving anything. A file speaks for its own signer only (and
	// for the keys it verifiably rotated from): a publisher's file may
	// not revoke another publisher, nor another publisher's route that
	// happens to carry the same number.
	//
	// The key this very file rotates from is revoked AFTER the save, not
	// before: the save carries that key's routes over to the new one
	// only while the old key is still trusted, and a rotation that
	// answers a leaked key must leave the person with the new key's
	// routes. It is revoked whether or not the save succeeds.
	revokePrior := false
	if parsed.Revocation != nil {
		for _, p := range parsed.Revocation.RevokedPublishers {
			if scope.prior != "" && equalHex(p, scope.prior) {
				revokePrior = true
				continue
			}
			if !equalHex(p, fp.Hex) && !containsHex(chain, p) {
				continue
			}
			_ = st.MarkPublisherRevoked(p, "in-archive", "carried in bundle revocation.json", time.Now().UTC())
		}
		// Routes referenced for revocation are revoked even if we are
		// also importing them: the signer's, and those still held under
		// a key it verifiably rotated from (a rotation carries over only
		// the routes its file names, so the old key may keep others).
		for _, rid := range parsed.Revocation.RevokedRoutes {
			_ = st.MarkRouteRevoked(fp.Hex, rid)
			for _, k := range chain {
				_ = st.MarkRouteRevoked(k, rid)
			}
		}
	}

	pubInput := PublisherInput{
		Fingerprint:    fp.Hex,
		DisplayName:    parsed.Manifest.Publisher.Name,
		TrustLevel:     trustLevel,
		KeyStatus:      "active",
		FirstSeen:      bucket,
		LastSeenBundle: bucket,
		RotationChain:  chain,
		RotatedFrom:    scope.prior,
		Replace:        scope.replace,
	}

	// FRP-2: bundle-level RelayPack metadata is denormalised onto
	// every per-candidate RelayPackMeta. Compute the canonical
	// shared_risk_graph JSON once.
	var rpID, rpFreshness, rpGraphJSON, rpMirrors string
	hasRP := parsed.Manifest.RelayPack != nil
	if hasRP {
		rpID = parsed.Manifest.RelayPack.RelayPackID
		rpFreshness = parsed.Manifest.RelayPack.FreshnessURL
		// Raw bytes, ferried unverified; see RelayPackMeta. Oversized
		// is dropped rather than truncated: a truncated document
		// cannot verify, so keeping a prefix would only move the
		// failure somewhere less obvious.
		if len(parsed.FreshnessMirrorsJSON) <= bundle.MaxFreshnessMirrorsBytes {
			rpMirrors = string(parsed.FreshnessMirrorsJSON)
		}
		if g, err := json.Marshal(parsed.Manifest.RelayPack.SharedRiskGraph); err == nil {
			rpGraphJSON = string(g)
			if rpGraphJSON == "null" {
				rpGraphJSON = "[]"
			}
		}
	}

	// UsableRoutes, NOT parsed.Manifest.Routes. Verification has already
	// decided that a route naming a transport family this build does not
	// know is droppable rather than fatal (spec_version >= 5); walking
	// the raw list here would quietly undo that decision and persist a
	// route whose family nothing downstream can dial — the "mints but
	// cannot be dialled" failure, reached from the recipient side.
	//
	// At spec_version <= 4 this is a no-op: an unknown family there
	// fails the whole bundle before this line is reached.
	var routes []RouteInput
	//
	// plan.routes is UsableRoutes filtered once more: a RelayPack route
	// with no outbound is not stored (endpoint_plan.go rule 2), and one
	// whose signed endpoint was merged into credentials the device
	// already holds carries the MERGED profile, not the pack's.
	for _, pr := range plan.routes {
		r, profile := pr.route, pr.profile
		storedID := pr.storedID
		if storedID == "" {
			storedID = r.ID
		}
		ri := RouteInput{
			RouteID:         storedID,
			ManifestRouteID: r.ID,
			TransportFamily: r.TransportFamily,
			ScarcityClass:   r.ScarcityClass,
			Engine:          "sing-box",
			SourceType:      mapSourceType(parsed.Manifest.Bundle.Type),
			ModesAllowed:    modesFor(r.ScarcityClass),
			ExpiresAt:       r.ValidUntil,
			ImportedAt:      bucket,
			TrustState:      trustStateFromLevel(trustLevel),
			Profile:         append([]byte(nil), profile...),
			Endpoint:        append([]byte(nil), pr.endpoint...),
		}
		if len(pr.standby) > 0 {
			ri.Standby = append([]byte(nil), pr.standby...)
		}
		if len(pr.endpoint) > 0 {
			ri.SignedAt = parsed.Manifest.Bundle.CreatedAt
			ri.EngineConfig = bundle.EngineFamilyConfig(r.FamilySpecificConfig)
			if len(members.secret) > 0 {
				ri.UpdateSecret = append([]byte(nil), members.secret...)
			}
			if len(members.carriers) > 0 {
				ri.UpdateCarriers = append([]byte(nil), members.carriers...)
			}
			if len(members.fieldTest) > 0 {
				ri.FieldTestMember = append([]byte(nil), members.fieldTest...)
			}
		}
		if hasRP {
			entry, err := bundle.ParseRelayPackEntry(r.FamilySpecificConfig)
			if err == nil && entry != nil {
				modJSON := ""
				if len(entry.Modifiers) > 0 {
					if mb, mErr := json.Marshal(entry.Modifiers); mErr == nil {
						modJSON = string(mb)
					}
				}
				ri.RelayPack = &RelayPackMeta{
					ExposureMode:        entry.ExposureMode,
					FamilyClass:         entry.FamilyClass,
					ProbingRiskClass:    entry.ProbingRiskClass,
					PublicRiskTags:      append([]string(nil), entry.PublicRiskTags...),
					OriginRiskTags:      append([]string(nil), entry.OriginRiskTags...),
					ModifiersJSON:       modJSON,
					RelayPackID:         rpID,
					FreshnessURL:        rpFreshness,
					SharedRiskGraphJSON: rpGraphJSON,

					FreshnessMirrorsJSON: rpMirrors,
				}
			}
			// errors.Is(err, bundle.ErrNoRelayPack) means this candidate
			// has no `_relaypack`; the validator already enforces RP-uniformity
			// rules (RP001 fires when bundle slot is nil but at least one
			// candidate carries _relaypack). Leaving RelayPack=nil here is
			// the legacy path for that route within an otherwise-RelayPack
			// bundle — at V1.5 the validator does not require _relaypack on
			// every candidate, so this is intentional.
		}
		routes = append(routes, ri)
	}
	saveErr := st.SaveImport(pubInput, routes)
	if revokePrior {
		_ = st.MarkPublisherRevoked(scope.prior, "in-archive", "carried in bundle revocation.json", time.Now().UTC())
	}
	if saveErr != nil {
		if h := heldBy(saveErr); h != nil {
			return Verdict{Kind: VerdictRejected, Reason: ReasonPackHeldByOtherCard,
				Fingerprint: fp.Hex, HeldBy: h}, saveErr
		}
		return Verdict{Kind: VerdictRejected, Reason: "save_failed",
			Fingerprint: fp.Hex}, saveErr
	}

	// RouteCount is what the user is shown ("imported N routes"), so it
	// counts the routes actually stored, not the routes the manifest
	// listed. Those differ only when a spec_version >= 5 pack carried a
	// family from a newer build; reporting the manifest's number there
	// would promise routes that are not in the route list.
	v := Verdict{
		Kind:        VerdictImported,
		Fingerprint: fp.Hex, HexEN: rendered.EN, HexFA: rendered.FA,
		BundleID: parsed.Manifest.Bundle.ID, RouteCount: len(routes),
		Merged: plan.merged, Unavailable: plan.unavailable,
	}
	_ = firstSeen
	return v, nil
}

// readRotationChain extracts trust/rotation.json from the .sbp body without
// re-parsing the whole archive policy. Returns nil if the archive does not
// carry one.
func readRotationChain(body []byte) (*RotationChainDoc, error) {
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	// Re-walk the zip — bundle-go does not currently expose extras.
	// Instead, rely on naming convention by re-reading the zip file.
	for name := range parsed.Profiles {
		_ = name
	}
	chain, ok := readZipFile(body, "trust/rotation.json")
	if !ok {
		return nil, nil
	}
	var doc RotationChainDoc
	if err := json.Unmarshal(chain, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// rotationOldPubPath is the member that may carry the old root's public
// key for a rotation document without old_root_pub_hex.
const rotationOldPubPath = "trust/old.pub"

// verifyRotation checks a rotation document in full: version and kind,
// the old fingerprint, the new key (the file's own), the window, and the
// OLD root's signature over the canonical document. The old public key
// is the document's old_root_pub_hex, else oldPubMember; it must hash to
// oldFP. Without it, or with any signature that does not verify, the
// chain is refused: everything a rotation allows (the old key's routes
// carried over, the old key revoked, the old key kept on the new pin)
// rests on the old key having signed it.
func verifyRotation(doc RotationChainDoc, oldPubMember, newPub []byte, oldFP string, now time.Time) error {
	if doc.V != 1 || doc.Kind != "root_rotation" {
		return errors.New("rotation chain: bad version/kind")
	}
	if oldFP == "" || !equalHex(doc.OldRootFingerprintHex, oldFP) {
		return errors.New("rotation chain: old fingerprint mismatch")
	}
	declared, err := hex.DecodeString(doc.NewRootPubHex)
	if err != nil || !bytes.Equal(declared, newPub) {
		return errors.New("rotation chain: new pub mismatch")
	}
	from, err1 := time.Parse(time.RFC3339, doc.TransitionStartsAt)
	until, err2 := time.Parse(time.RFC3339, doc.TransitionEndsAt)
	if err1 != nil || err2 != nil {
		return errors.New("rotation chain: bad timestamps")
	}
	if now.Before(from) || !now.Before(until) {
		return errors.New("rotation chain: outside window")
	}
	oldPub := oldPubMember
	if doc.OldRootPubHex != "" {
		if oldPub, err = hex.DecodeString(doc.OldRootPubHex); err != nil {
			return errors.New("rotation chain: bad old pub hex")
		}
	}
	if len(oldPub) != ed25519.PublicKeySize {
		return errors.New("rotation chain: no old root public key")
	}
	if !equalHex(bundle.PublisherFingerprint(oldPub).Hex, oldFP) {
		return errors.New("rotation chain: old pub does not match the old fingerprint")
	}
	sig, err := hex.DecodeString(doc.SignatureHex)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("rotation chain: bad signature hex")
	}
	if !ed25519.Verify(ed25519.PublicKey(oldPub), canonicalRotation(doc), sig) {
		return errors.New("rotation chain: not signed by the old root")
	}
	return nil
}

// fileUpdateSecret is the update secret a file carries, canonicalised,
// or nil (absent or malformed: a malformed one is absent, never a
// refusal; the file's standby codes then work in the plain form only).
func fileUpdateSecret(body []byte) []byte {
	u, err := bundle.ReadUpdateSecret(body)
	if err != nil {
		return nil
	}
	raw, err := bundle.MarshalUpdateSecret(*u)
	if err != nil {
		return nil
	}
	return raw
}

// fileMembers are the per-recipient update members a file carries,
// canonicalised; nil where absent or malformed.
type fileMembers struct {
	secret    []byte
	carriers  []byte
	fieldTest []byte
}

// readFileMembers reads the per-recipient members of a file.
func readFileMembers(body []byte) fileMembers {
	return fileMembers{secret: fileUpdateSecret(body), carriers: fileUpdateCarriers(body),
		fieldTest: fileFieldTestMember(body)}
}

// fileFieldTestMember is the tester member a file carries, canonicalised,
// or nil (absent or malformed: a malformed one is absent, never a
// refusal; the phone is then simply not a tester).
func fileFieldTestMember(body []byte) []byte {
	m, err := bundle.ReadFieldTestMember(body)
	if err != nil {
		return nil
	}
	raw, err := bundle.MarshalFieldTestMember(*m)
	if err != nil {
		return nil
	}
	return raw
}

// fileUpdateCarriers is the carriers member a file carries, canonicalised,
// or nil (absent or malformed: a malformed one is absent, never a
// refusal; the ladder then has no git tag or DNS carrier for the relay).
func fileUpdateCarriers(body []byte) []byte {
	c, err := bundle.ReadUpdateCarriers(body)
	if err != nil {
		return nil
	}
	raw, err := bundle.MarshalUpdateCarriers(*c)
	if err != nil {
		return nil
	}
	return raw
}

// readZipFile is a minimal helper that unzips a single named entry.
func readZipFile(body []byte, name string) ([]byte, bool) {
	// Use archive/zip directly here to avoid changing bundle-go's surface.
	return readSingleZipEntry(body, name)
}
