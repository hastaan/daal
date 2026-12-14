package trust

import (
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/core/internal/selection"
	"daal/core/routestore"
)

// StoreAdapter wires a routestore.Store to the importer.State interface.
type StoreAdapter struct {
	S *routestore.Store

	// ModifierPlatformPolicy is the FRP-12 importer-side platform
	// gate. Nil is intentionally fail-closed for modifier-bearing
	// routes: at FRP-12 ship every modifier spec is PENDING, so no
	// modifier kind is importable until a later censor-lab PASS phase
	// wires a concrete policy.
	ModifierPlatformPolicy ModifierPlatformPolicy

	// ModifierRuntimeGOOS and ModifierDesktopHint are test/embedding
	// overrides for the modifier platform gate. Empty RuntimeGOOS uses
	// runtime.GOOS. DesktopHint defaults true for desktop GOOS values
	// (linux/darwin/windows), false for android/ios.
	ModifierRuntimeGOOS string
	ModifierDesktopHint bool

	// OnRoutesRemoved, when set, is called after SaveImport has removed
	// rows that the file it saved supersedes (removeSuperseded), with
	// their keys: the engine drops what it keeps beside them (core/abi).
	// Called without any lock of the store's.
	OnRoutesRemoved func(routeIDs []string)

	// OnRouteRebound, when set, is called after SaveImport has saved a
	// route whose id now names another server than before (route
	// identity: route_identity.go) and has reset the row's history: the
	// engine drops what it keeps beside the row (core/abi). Called
	// without any lock of the store's, once per such route, right after
	// its row is saved.
	OnRouteRebound func(routeID string)

	// OnRouteRefreshed, when set, is called after SaveImport has saved
	// a route this device already held, on the SAME server, with a
	// profile that differs from the one it held (new credentials, most
	// often: the publisher revoked the old ones on the relay and sent a
	// new file; route_identity.go profileChanged). The route's history
	// is about the same server and stays; what the engine charged the
	// old profile with — the path manager's cooldown, a failed connect's
	// verdict — goes (core/abi routeRefreshed), so the next connect
	// tries the new one at once. Called without any lock of the store's,
	// once per such route, after every route of the file is saved.
	OnRouteRefreshed func(routeID, family string)

	// VerifyMirrors, when set, returns the fingerprint of the publisher
	// whose signature on raw (a pack's trust/freshness-mirrors.json)
	// verifies for pack now, among those ok accepts; "" when none does.
	// core/abi sets it to refresh.MirrorDocumentSigner. SaveImport
	// stores a file's document only when it is signed by the file's own
	// signer (or the key it verifiably rotated from): the member is not
	// covered by manifest.sig, and another key's document under this
	// pack's slot would make the pack's mirrors fail verification.
	// Unset, the document is stored as it came (as before).
	VerifyMirrors func(raw []byte, pack string, ok func(fp string) bool) string

	// OwnerRepair, when set, runs the one-time owner repair
	// (owner_repair.go) on S; core/abi sets it to log what it did.
	// Unset, EnsureOwnerRepair runs RepairRouteOwners.
	OwnerRepair func() error

	// fixtures: the once-per-adapter drop of the fixture publishers
	// (fixture_publishers.go, LOOKUP-3).
	fixtures fixtureDrop
}

// EnsureOwnerRepair runs the one-time owner repair if it has not run on
// this store, and returns an error when it still has not: nothing may
// be saved beside rows the repair has not looked at (its label rule
// would then judge rows this build wrote, which are fine).
func (a *StoreAdapter) EnsureOwnerRepair() error {
	// The fixture pins an older build wrote (LOOKUP-3) go first, once:
	// nothing they sign is to be trusted.
	a.EnsureFixturePublishersDropped()
	if done, err := a.S.OwnerRepairDone(); err == nil && done {
		return nil
	}
	var runErr error
	if a.OwnerRepair != nil {
		runErr = a.OwnerRepair()
	} else {
		_, runErr = RepairRouteOwners(a.S, "")
	}
	done, err := a.S.OwnerRepairDone()
	if err == nil && done {
		return nil
	}
	if runErr == nil {
		runErr = err
	}
	return fmt.Errorf("trust: route owners not checked yet: %v", runErr)
}

// ModifierPlatformPolicy is the trust-package view of the FRP-12
// modifier allow-list. It deliberately avoids exporting
// core/internal/selection types through StoreAdapter's public shape.
type ModifierPlatformPolicy func(kind string) ModifierPlatformAllow

// ModifierPlatformAllow is one modifier kind's import-time platform
// policy. Pass=false rejects the kind regardless of platform.
type ModifierPlatformAllow struct {
	Pass      bool
	Platforms []string
}

// FreshnessMirrorsKey is the secrets_kv key holding one pack's raw,
// unverified `trust/freshness-mirrors.json` as it arrived in the .sbp.
//
// It lives in this package rather than in core/refresh (which reads it)
// because core/refresh already depends on core/trust and the reverse
// edge would be a cycle. The writer therefore owns the name, and the
// reader aliases it — one spelling, checked by the compiler, which is
// the whole reason this value goes missing when it goes missing.
func FreshnessMirrorsKey(relayPackID string) string {
	return "freshness-mirrors:" + relayPackID
}

// RouteEndpointKey is the secrets_kv key holding one route's SIGNED
// endpoint commitment (bundle.Endpoint JSON), written by SaveImport
// from a manifest whose signature the importer has just verified.
//
// The profile beside it ("route:<id>") is the outbound the engine
// dials, and nothing signs those bytes. The commitment is what the
// outbound is held to: at import (bundle/go/importer planRoutes) and
// again at set-route (core/abi), so no path that writes a profile can
// make the engine dial somewhere the publisher did not sign.
func RouteEndpointKey(routeID string) string { return "endpoint:" + routeID }

// RouteEndpointSignedAtKey is the secrets_kv key holding the signed
// manifest's bundle.created_at for the manifest that route's endpoint
// commitment came from. It is written and deleted together with
// RouteEndpointKey, and read back by DeviceRoute so the importer can
// refuse to merge a signed skeleton that is OLDER than what the route
// holds (bundle/go/importer planRoutes, rule 4): the skeleton is public
// and an in-place key rotation keeps the pack id, so without this an
// old file would silently return a phone to a burned relay key.
func RouteEndpointSignedAtKey(routeID string) string { return "endpoint-signed-at:" + routeID }

// DeviceRoute implements importer.DeviceRoutes: what this device
// already holds for a route id, so the importer can apply a NEW signed
// endpoint to credentials that are already here instead of replacing a
// working profile with a credential-less one.
func (a *StoreAdapter) DeviceRoute(routeID string) (importer.DeviceRoute, bool, error) {
	row, err := a.S.GetRoute(routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return importer.DeviceRoute{}, false, nil
	}
	if err != nil {
		return importer.DeviceRoute{}, false, err
	}
	// A revoked or expired route is not something to carry forward, nor
	// is one whose owner could not be proven (owner_repair.go): its
	// credentials may be another relay's.
	if row.TrustState == "revoked" || row.TrustState == "expired" || row.NeedsReimport {
		return importer.DeviceRoute{}, false, nil
	}
	profile, err := a.S.GetSecret("route:" + routeID)
	if err != nil {
		// No readable profile is "nothing to merge", not a failed import.
		return importer.DeviceRoute{}, false, nil
	}
	// Absent (a route stored before these were kept) is not an error:
	// the importer then declines file-path merges into this route.
	endpoint, _ := a.S.GetSecret(RouteEndpointKey(routeID))
	signedAt, _ := a.S.GetSecret(RouteEndpointSignedAtKey(routeID))
	return importer.DeviceRoute{
		PublisherFingerprint: row.PublisherID,
		RelayPackID:          row.RelayPackID,
		TransportFamily:      row.TransportFamily,
		Profile:              profile,
		Endpoint:             endpoint,
		SignedAt:             string(signedAt),
	}, true, nil
}

// RouteCommitted implements importer.CommittedRoutes: does this device
// hold a route under that id that is bound to a signed endpoint, or
// that belongs to a RelayPack? Asked of the row in ANY trust state — an
// expired or revoked committed route is still not one an
// unauthenticated route may take the place of. A commitment that is
// present but unreadable counts as present (fail closed). A commitment
// left behind by a route the user has since removed does not: there is
// no route for it to protect.
func (a *StoreAdapter) RouteCommitted(routeID string) (bool, error) {
	row, err := a.S.GetRoute(routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.RelayPackID != "" {
		return true, nil
	}
	raw, err := a.S.GetSecret(RouteEndpointKey(routeID))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, nil
	}
	return len(raw) > 0, nil
}

// LookupPublisher implements importer.State.
func (a *StoreAdapter) LookupPublisher(fingerprint string) (importer.Pin, bool, error) {
	row, err := a.S.GetPublisher(fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return importer.Pin{}, false, nil
	}
	if err != nil {
		return importer.Pin{}, false, err
	}
	if row.Removed() {
		// The person removed this publisher; the row is only kept for
		// another relay's quarantined rows (routestore DeletePublisher).
		// It pins nothing: its next file asks the trust question.
		return importer.Pin{}, false, nil
	}
	return importer.Pin{
		TrustLevel:    row.TrustLevel,
		KeyStatus:     row.KeyStatus,
		DisplayName:   row.DisplayName,
		RotationChain: row.RotationChain,
	}, true, nil
}

// SaveImport implements importer.State. The publisher row is upserted, then
// each route row is inserted, then each route's profile bytes are
// age-encrypted into secrets_kv keyed by `route:<route_id>`.
func (a *StoreAdapter) SaveImport(p importer.PublisherInput, routes []importer.RouteInput) error {
	for _, r := range routes {
		if r.RelayPack == nil {
			continue
		}
		if err := a.rejectDisallowedModifiers(r.RelayPack.ModifiersJSON); err != nil {
			return fmt.Errorf("modifier platform gate route %s: %w", r.RouteID, err)
		}
	}
	// A route is only ever written by the publisher it belongs to (or,
	// after a verified key rotation, by the key that replaced it). The
	// importer maps every route to a key of its own publisher
	// (StoredRouteIDs); the store holds the line itself, BEFORE writing
	// anything, for any State wrapper and any caller.
	if err := a.EnsureOwnerRepair(); err != nil {
		return err
	}
	prior := a.rotationSource(p)
	if err := a.checkRouteOwners(p, prior, routes); err != nil {
		return err
	}
	// A commitment is sticky (bundle/go/importer endpoint_plan.go,
	// rule 5). The importer refuses this before it gets here; the store
	// holds the line itself, BEFORE writing anything, so that no other
	// caller and no State wrapper can overwrite a route that is checked
	// against its publisher's signature with one that is not — which
	// would also blank relay_pack_id and drop the stored commitment,
	// the two things core/abi routeEndpointGuard keys on.
	for _, r := range routes {
		if len(r.Endpoint) > 0 {
			continue
		}
		held, err := a.RouteCommitted(r.RouteID)
		if err != nil {
			return fmt.Errorf("save route %s: %w", r.RouteID, err)
		}
		if held {
			return fmt.Errorf("save route %s: %w", r.RouteID, importer.ErrEndpointDowngrade)
		}
	}

	pubRow := routestore.PublisherRow{
		PublisherID:       p.Fingerprint,
		DisplayName:       p.DisplayName,
		TrustLevel:        p.TrustLevel,
		FirstSeen:         p.FirstSeen,
		LastSeenBundle:    p.LastSeenBundle,
		KeyStatus:         p.KeyStatus,
		RotationChain:     p.RotationChain,
		RevocationSources: []string{},
	}
	// First-seen path keeps any existing FirstSeen; LookupPublisher would
	// have caught a pinned row earlier. We always overwrite LastSeenBundle.
	if existing, err := a.S.GetPublisher(p.Fingerprint); err == nil && !existing.Removed() {
		pubRow.FirstSeen = existing.FirstSeen
		pubRow.RevocationSources = existing.RevocationSources
		if pubRow.TrustLevel == "" {
			pubRow.TrustLevel = existing.TrustLevel
		}
	}
	if err := a.S.UpsertPublisher(pubRow); err != nil {
		return err
	}
	if err := a.S.AppendTrustAudit(p.Fingerprint, "*", p.TrustLevel,
		"import via Phase 1B importer", time.Now().UTC()); err != nil {
		return err
	}
	// A verified key rotation carries the old key's routes over to the
	// new one (compare and set: only rows the old key still holds).
	if prior != "" {
		for _, r := range routes {
			if _, err := a.S.RehomeRoute(r.RouteID, p.RotatedFrom, p.Fingerprint); err != nil {
				return fmt.Errorf("rehome route %s: %w", r.RouteID, err)
			}
		}
	}
	// A route id that now names another server (route_identity.go):
	// read before anything of the route is overwritten, reset as soon as
	// its row is.
	reboundSet := map[string]bool{}
	// A route on the same server whose profile changed (new credentials):
	// its history stays, its charges go (OnRouteRefreshed).
	var refreshed []importer.RouteInput
	for _, r := range routes {
		held, err := a.heldIdentity(r.RouteID)
		if err != nil || !held.ok {
			continue
		}
		heldProfile, _ := a.S.GetSecret("route:" + r.RouteID)
		var keep []byte
		if len(r.Profile) == 0 {
			keep = heldProfile
		}
		if held.otherServer(savedIdentity(r, keep)) {
			reboundSet[r.RouteID] = true
		} else if profileChanged(heldProfile, r.Profile) {
			refreshed = append(refreshed, r)
		}
	}
	// One pack's mirror set is denormalised onto every one of its
	// candidates; write it once.
	mirrorsSaved := map[string]bool{}
	for _, r := range routes {
		mid := r.ManifestRouteID
		if mid == "" {
			mid = r.RouteID
		}
		row := routestore.RouteRow{
			RouteID:         r.RouteID,
			ManifestRouteID: mid,
			TransportFamily: r.TransportFamily,
			Engine:          r.Engine,
			SourceType:      r.SourceType,
			PublisherID:     p.Fingerprint,
			PublisherLabel:  p.DisplayName,
			TrustState:      r.TrustState,
			ScarcityClass:   r.ScarcityClass,
			ModesAllowed:    r.ModesAllowed,
			ExpiresAt:       r.ExpiresAt,
			ImportedAt:      r.ImportedAt,
			// The engine's part of the signed family_specific_config
			// (importer RouteInput.EngineConfig; "" stores "{}"). Written
			// on every save, so a refreshed pack that drops its cover
			// names or its desync offer drops them here too.
			FamilySpecificConfigJSON: r.EngineConfig,
		}
		// FRP-2: copy parsed-and-validated RelayPack metadata onto
		// the routestore row when present. nil RelayPack leaves all
		// 9 RouteRow fields zero-valued (sentinel-empty per
		// schema defaults; legacy-route path).
		if r.RelayPack != nil {
			row.ExposureMode = r.RelayPack.ExposureMode
			row.FamilyClass = r.RelayPack.FamilyClass
			row.ProbingRiskClass = r.RelayPack.ProbingRiskClass
			row.PublicRiskTags = append([]string(nil), r.RelayPack.PublicRiskTags...)
			row.OriginRiskTags = append([]string(nil), r.RelayPack.OriginRiskTags...)
			row.ModifiersJSON = r.RelayPack.ModifiersJSON
			row.RelayPackID = r.RelayPack.RelayPackID
			row.FreshnessURL = r.RelayPack.FreshnessURL
			row.SharedRiskGraphJSON = r.RelayPack.SharedRiskGraphJSON
		}
		if err := a.S.UpsertRoute(row); err != nil {
			return fmt.Errorf("save route %s: %w", r.RouteID, err)
		}
		// The history of a route whose id now names another server is
		// about the server it replaced. A failure to clear it fails the
		// import: a fresh relay shown as "worked before" is the bug this
		// closes, and the person can import the file again.
		if reboundSet[r.RouteID] {
			delete(reboundSet, r.RouteID)
			if err := a.S.ResetRouteHistory(r.RouteID); err != nil {
				return fmt.Errorf("reset history %s: %w", r.RouteID, err)
			}
			if a.OnRouteRebound != nil {
				a.OnRouteRebound(r.RouteID)
			}
		}
		// FRP-8: park the pack's signed freshness mirror set where the
		// refresher can find it.
		//
		// This is the ONE seam every import path shares — .sbp file,
		// QR/URI paste, subscription refresh, bootstrap directory and
		// the freshness path itself all end at SaveImport — which is
		// why it is here and not sprinkled over the seven callers of
		// importer.ImportBytes. The row's FreshnessURL is a SINGLE url
		// (the manifest's legacy scalar); without this, a recipient
		// holding a 3-mirror pack polls one host until a refresh
		// succeeds, and the recipient who needs the other two is by
		// definition the one whose refreshes are failing.
		//
		// This entry is not covered by manifest.sig, so it is
		// attacker-writable in transit: a repackaged file can carry any
		// key's document. It is stored only when its signature is the
		// file's own signer's (or the key it verifiably rotated from),
		// for this pack, now (mirrorsSignedBy); anything else leaves
		// the slot as it was. core/refresh still verifies it against
		// the pinned key on every read, before any URL in it is
		// dialled, and nothing uses it as proof of who owns a pack.
		// Not storing it never fails the import — the pack and its
		// routes are the thing the user asked for; losing the spare
		// endpoints degrades recovery, refusing the import destroys
		// the route.
		if r.RelayPack != nil && r.RelayPack.RelayPackID != "" &&
			r.RelayPack.FreshnessMirrorsJSON != "" && !mirrorsSaved[r.RelayPack.RelayPackID] {
			mirrorsSaved[r.RelayPack.RelayPackID] = true
			raw := []byte(r.RelayPack.FreshnessMirrorsJSON)
			if a.mirrorsSignedBy(raw, r.RelayPack.RelayPackID, p.Fingerprint, prior) {
				_ = a.S.PutSecret(FreshnessMirrorsKey(r.RelayPack.RelayPackID), raw)
			}
		}
		if len(r.Profile) > 0 {
			if err := a.S.PutSecret("route:"+r.RouteID, r.Profile); err != nil {
				return fmt.Errorf("save profile %s: %w", r.RouteID, err)
			}
		}
		// The signed endpoint travels with the profile it bounds. A
		// failure to store it FAILS the import: a RelayPack route with
		// no stored commitment is one the engine refuses to dial
		// (core/abi routeEndpointGuard), so carrying on would list a
		// route that cannot be activated. A route that is not part of
		// a RelayPack has none; the only commitment that can still be
		// under its id here is one left behind by a route the user has
		// since removed (a route that still exists and is committed
		// was refused at the top of this function), and that one must
		// not stay behind to veto the new route.
		if len(r.Endpoint) > 0 {
			// The standby travels with the commitment it stands beside
			// (saveStandby): what this device held there is removed
			// FIRST, so every state a failure can leave behind is
			// narrower than either the old or the new one.
			if err := a.forgetStandby(r.RouteID, len(r.Standby) == 0); err != nil {
				return fmt.Errorf("save standby %s: %w", r.RouteID, err)
			}
			if err := a.S.PutSecret(RouteEndpointKey(r.RouteID), r.Endpoint); err != nil {
				return fmt.Errorf("save endpoint %s: %w", r.RouteID, err)
			}
			// When that endpoint was signed. Written on every save so
			// it always describes the commitment beside it; a failure
			// fails the import for the same reason as above, and
			// because a commitment with a stale date would let an older
			// signed skeleton be merged over it.
			if r.SignedAt == "" {
				_ = a.S.DeleteSecret(RouteEndpointSignedAtKey(r.RouteID))
			} else if err := a.S.PutSecret(RouteEndpointSignedAtKey(r.RouteID), []byte(r.SignedAt)); err != nil {
				return fmt.Errorf("save endpoint date %s: %w", r.RouteID, err)
			}
			if len(r.Standby) > 0 {
				if err := a.S.PutSecret(bundle.StandbyStoreKey(r.RouteID), append([]byte(nil), r.Standby...)); err != nil {
					return fmt.Errorf("save standby %s: %w", r.RouteID, err)
				}
			}
			a.saveUpdateSecret(r.RouteID, r.UpdateSecret)
			a.saveUpdateCarriers(r.RouteID, r.UpdateCarriers)
			a.saveFieldTestMember(r.RouteID, r.FieldTestMember, r.EngineConfig)
		} else {
			// No commitment: no standby either. Removed before the
			// commitment, for the same reason as above.
			if err := a.forgetStandby(r.RouteID, true); err != nil {
				return fmt.Errorf("save standby %s: %w", r.RouteID, err)
			}
			_ = a.S.DeleteSecret(RouteEndpointKey(r.RouteID))
			_ = a.S.DeleteSecret(RouteEndpointSignedAtKey(r.RouteID))
			_ = a.S.DeleteSecret(bundle.UpdateSecretStoreKey(r.RouteID))
			_ = a.S.DeleteSecret(bundle.UpdateCarriersStoreKey(r.RouteID))
			_ = a.S.DeleteSecret(bundle.FieldTestMemberStoreKey(r.RouteID))
		}
	}
	if a.OnRouteRefreshed != nil {
		for _, r := range refreshed {
			a.OnRouteRefreshed(r.RouteID, r.TransportFamily)
		}
	}
	a.replaceCard(p)
	a.removeSuperseded(p, prior)
	return nil
}

// replaceCard removes, after a successful save, the card the person
// chose to put this file in place of (p.Replace; routestore
// ReplaceCard). It runs only here, once every check has passed and the
// file's rows are written, so a refused or failed import leaves that
// card in place. A failure is not the import's: the card stays listed
// and Remove file takes it.
func (a *StoreAdapter) replaceCard(p importer.PublisherInput) {
	c := replacedCard(p.Replace)
	if c == nil || sameFP(c.PublisherID, p.Fingerprint) || sameFP(c.PublisherID, p.RotatedFrom) {
		return
	}
	removed, err := a.S.ReplaceCard(*c)
	if err != nil || len(removed) == 0 {
		return
	}
	if a.OnRoutesRemoved != nil {
		a.OnRoutesRemoved(removed)
	}
}

// mirrorsSignedBy reports whether raw is a mirror document for pack,
// valid now, signed by fp or prior (VerifyMirrors). Without a verifier
// it is true: the document is stored as it came.
func (a *StoreAdapter) mirrorsSignedBy(raw []byte, pack, fp, prior string) bool {
	if a.VerifyMirrors == nil {
		return true
	}
	ok := func(s string) bool { return sameFP(s, fp) || sameFP(s, prior) }
	s := a.VerifyMirrors(raw, pack, ok)
	return s != "" && ok(s)
}

// rotationSource is p.RotatedFrom when it names a pinned publisher that
// is not revoked (the importer verified the chain), "" otherwise.
func (a *StoreAdapter) rotationSource(p importer.PublisherInput) string {
	if p.RotatedFrom == "" || sameFP(p.RotatedFrom, p.Fingerprint) {
		return ""
	}
	old, err := a.S.GetPublisher(p.RotatedFrom)
	if err != nil || old.TrustLevel == "revoked" || old.KeyStatus == "revoked" || old.Removed() {
		return ""
	}
	return p.RotatedFrom
}

// checkRouteOwners refuses, before anything is written, a save that
// would touch a row of another publisher, a quarantined row, or a relay
// pack another publisher's live rows hold (other than the card the
// person chose to replace, p.Replace). prior is rotationSource(p).
// Nothing unsigned (a row's label, a mirror document) lets a file past
// it.
func (a *StoreAdapter) checkRouteOwners(p importer.PublisherInput, prior string, routes []importer.RouteInput) error {
	packs := map[string]bool{}
	for _, r := range routes {
		if r.RelayPack != nil && r.RelayPack.RelayPackID != "" {
			packs[r.RelayPack.RelayPackID] = true
		}
		row, err := a.S.GetRoute(r.RouteID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("save route %s: %w", r.RouteID, err)
		}
		if row.NeedsReimport {
			return fmt.Errorf("save route %s: %w (quarantined)", r.RouteID, importer.ErrRouteOwnerConflict)
		}
		if sameFP(row.PublisherID, p.Fingerprint) || (prior != "" && sameFP(row.PublisherID, prior)) {
			continue
		}
		return fmt.Errorf("save route %s: %w", r.RouteID, importer.ErrRouteOwnerConflict)
	}
	for pack := range packs {
		h, held, err := a.S.PackHeldByOtherThan(pack, replacedCard(p.Replace), p.Fingerprint, prior)
		if err != nil {
			return fmt.Errorf("save pack: %w", err)
		}
		if held {
			return fmt.Errorf("save pack %s: %w", pack, packHeld(pack, h))
		}
	}
	return nil
}

// removeSuperseded removes, after a successful save, the quarantined
// rows the file replaces (routestore DeleteSuperseded): those whose
// owner is its signer or the key it verifiably rotated from. A failure
// is not the import's: the rows stay refused at connect and the next
// save of the file tries again.
func (a *StoreAdapter) removeSuperseded(p importer.PublisherInput, prior string) {
	removed, err := a.S.DeleteSuperseded(p.Fingerprint, prior)
	if err != nil || len(removed) == 0 {
		return
	}
	if a.OnRoutesRemoved != nil {
		a.OnRoutesRemoved(removed)
	}
}

func sameFP(a, b string) bool { return a != "" && strings.EqualFold(a, b) }

// saveUpdateSecret keeps the update secrets of the files a route came in
// (bundle.UpdateSecretStoreKey: a short list of members, newest first)
// beside its commitment (specs/update-ladder-v2.md §2, "On the device").
//
// THE RULES (bundle.MergeHeldUpdateSecrets). Nothing arriving costs the
// phone a secret it holds: a refresh carries only the signed skeleton,
// an older file has no secret or an older one, and the member is not
// signed, so a re-imported old copy of one's own file or a planted
// member must not replace the secret that opens the next code. A person's
// secret goes first in the list (up to bundle.MaxHeldUpdateSecrets
// distinct ones; extra ones are harmless, the signed commitment decides).
// An Everyone secret is written only where no person's secret is held,
// so importing the family's Everyone file after one's own does not turn
// the wrapped code one is sent back into "not for any file on this
// phone".
//
// A failure here does NOT fail the import: the routes are what the user
// asked for, and without the secret the standby code still works in the
// plain form. The secret is never logged.
func (a *StoreAdapter) saveUpdateSecret(routeID string, raw []byte) {
	if len(raw) == 0 {
		return
	}
	held, _ := a.S.GetSecret(bundle.UpdateSecretStoreKey(routeID))
	next, ok := bundle.MergeHeldUpdateSecrets(held, raw)
	if !ok {
		return
	}
	_ = a.S.PutSecret(bundle.UpdateSecretStoreKey(routeID), next)
}

// saveUpdateCarriers keeps the carriers member of the file a route came
// in (bundle.UpdateCarriersStoreKey; specs/update-ladder-v2.md §4.5)
// beside its commitment: WHERE the ladder reads this relay's notes.
//
// THE RULES. A valid member replaces what is held (the publisher moved
// the repository or zone, or switched a carrier off: {"v":1} names none
// and is kept as such). A save without one (a refresh carries only the
// signed skeleton; an older file has none; a malformed one is absent)
// keeps what is held. The member is not signed; what a planted one can
// and cannot do is in bundle/go/bundle/update_carriers.go: it changes
// where the phone looks, never what it trusts.
//
// A failure here does NOT fail the import, and the member is never
// logged (it names the publisher's repository and zone).
func (a *StoreAdapter) saveUpdateCarriers(routeID string, raw []byte) {
	if len(raw) == 0 {
		return
	}
	c, err := bundle.ParseUpdateCarriersJSON(raw)
	if err != nil {
		return
	}
	canon, err := bundle.MarshalUpdateCarriers(*c)
	if err != nil {
		return
	}
	_ = a.S.PutSecret(bundle.UpdateCarriersStoreKey(routeID), canon)
}

// saveFieldTestMember keeps the tester member of the file a route came
// in (bundle.FieldTestMemberStoreKey; specs/field-test-v1.md §1.2) in
// secrets_kv beside its commitment. It holds the report inbox URL and
// the upload token: never on the route row, never logged, never copied
// by a share, delegate or export path.
//
// THE RULES. A valid member replaces what is held when what is held is
// absent or unusable, fails the gate on the row being saved
// (engineConfig, bundle.FieldTestGateFromEngineConfig; §1.1 rule 5), or
// has an `until` on or before the new one's (so re-importing an OLD
// tester file cannot swap a current member for a revoked slot). A save
// without one (a refresh carries only the signed skeleton; an older
// file or the Everyone file has none; a malformed one is absent) keeps
// what is held. A failure here does NOT fail the import.
func (a *StoreAdapter) saveFieldTestMember(routeID string, raw []byte, engineConfig string) {
	if len(raw) == 0 {
		return
	}
	m, err := bundle.ParseFieldTestMemberJSON(raw)
	if err != nil {
		return
	}
	canon, err := bundle.MarshalFieldTestMember(*m)
	if err != nil {
		return
	}
	key := bundle.FieldTestMemberStoreKey(routeID)
	if heldRaw, err := a.S.GetSecret(key); err == nil && len(heldRaw) > 0 {
		if held, err := bundle.ParseFieldTestMemberJSON(heldRaw); err == nil {
			gate, _ := bundle.FieldTestGateFromEngineConfig(engineConfig)
			// Dates are canonical YYYY-MM-DD, so they order as strings.
			if held.Matches(gate) && held.Until > m.Until {
				return
			}
		}
	}
	_ = a.S.PutSecret(key, canon)
}

// forgetStandby removes the route's stored `_standby`
// (bundle.StandbyStoreKey) and, when withKey, any standby key accepted
// for it (bundle.StandbyKeyStoreKey: 16 raw bytes).
//
// THE STANDBY AND ITS COMMITMENT (specs/relaypack-v1.md "`_standby`
// key", "On the device"). `_standby` names a second address of the
// relay; the set-route guard (core/abi routeEndpointGuard) lets an
// outbound sit there only while it is stored. The store has no
// transaction across secrets, so SaveImport orders the writes instead:
// the old standby goes first, then the commitment is written, then the
// new standby. A failure at any step leaves the route with NO standby
// beside whichever commitment it holds — never an old address beside a
// new commitment (a publisher may have released that address), and
// never a new one beside an old commitment. Every step that fails
// fails the import, as a commitment that cannot be stored does.
//
// The key is kept when the new pack still carries a `_standby`: a key
// only ever opens the commitment it hashes to (bundle Standby.Matches,
// checked at every connect), so one that does not match the new
// commitment is inert, and one that does was accepted for exactly this
// address. A pack WITHOUT `_standby` removes it: the publisher has
// withdrawn the standby, and the address inside the key may already be
// someone else's.
func (a *StoreAdapter) forgetStandby(routeID string, withKey bool) error {
	if err := a.S.DeleteSecret(bundle.StandbyStoreKey(routeID)); err != nil {
		return err
	}
	if withKey {
		return a.S.DeleteSecret(bundle.StandbyKeyStoreKey(routeID))
	}
	return nil
}

func (a *StoreAdapter) rejectDisallowedModifiers(modifiersJSON string) error {
	if modifiersJSON == "" || modifiersJSON == "null" || modifiersJSON == "[]" {
		return nil
	}
	goos := a.ModifierRuntimeGOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	policy := selection.PolicyFn(func(kind string) selection.AllowOf {
		if a.ModifierPlatformPolicy == nil {
			return selection.MakeAllow(false)
		}
		allow := a.ModifierPlatformPolicy(kind)
		return selection.MakeAllow(allow.Pass, allow.Platforms...)
	})
	return selection.RejectByPlatform(modifiersJSON, goos, a.modifierDesktopHint(goos), policy)
}

func (a *StoreAdapter) modifierDesktopHint(goos string) bool {
	if a.ModifierDesktopHint {
		return true
	}
	switch goos {
	case "linux", "darwin", "windows":
		return true
	default:
		return false
	}
}

// MarkPublisherRevoked implements importer.State.
func (a *StoreAdapter) MarkPublisherRevoked(fingerprint, source, reason string, now time.Time) error {
	return MarkRevoked(a.S, fingerprint, reason, source, now)
}

// MarkRouteRevoked implements importer.State: publisherFP's route with
// that manifest id, and no other publisher's route of the same number.
func (a *StoreAdapter) MarkRouteRevoked(publisherFP, manifestRouteID string) error {
	_, err := a.S.MarkPublisherRouteRevoked(publisherFP, manifestRouteID)
	return err
}
