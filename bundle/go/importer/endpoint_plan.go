package importer

// endpoint_plan.go — what an import DOES with each route of a RelayPack,
// decided before anything is shown to the user or written to the store.
//
// Three rules, and every import path (file, QR, trust prompt, freshness)
// goes through the same function so they cannot drift apart:
//
//  1. AUTHENTICATED ENDPOINT. A route whose profile carries an outbound
//     must match the endpoint its publisher signed for it
//     (bundle.CheckOutbound). One route that does not match refuses the
//     WHOLE pack with a reason of its own — it is evidence the file was
//     altered after signing, and that is not a question to put to the
//     user as a trust prompt. A RelayPack route that carries an outbound
//     and no commitment at all is refused the same way: it is a format
//     that cannot say where it points.
//
//  2. NOTHING UNCONNECTABLE IS STORED. A route whose profile holds no
//     outbound — the signed skeleton's metadata-only profile, or a route
//     the minter marked `_daal_unavailable` — is never written as a
//     route. It is reported in Verdict.Unavailable so the UI can say
//     what is missing; it cannot be listed, selected or activated,
//     because it does not exist on the device.
//
//  3. A SIGNED ENDPOINT IS MERGED INTO CREDENTIALS THE DEVICE HOLDS. If
//     the device already has a working profile for that route, from the
//     same publisher, the new signed endpoint is applied to it and the
//     credentials are kept (bundle.MergeEndpoint). This is what lets the
//     publisher put the credential-less signed pack on the freshness
//     mirrors: after an address move or a cover-host change the phone
//     repairs itself and nobody is handed a file. A route that cannot be
//     merged is LEFT EXACTLY AS IT WAS. A profile that yields no
//     outbound never replaces one that does.
//
//  4. A FILE ONLY MOVES A ROUTE FORWARD. The credential-less signed
//     pack is public by design — it is what the freshness mirrors
//     serve — so anybody can keep an old one, and an in-place rotation
//     (port, cover host, REALITY key, TLS key) does not change the pack
//     id. Without a publisher-signed statement of succession (the
//     freshness document, which has its own sequence high-water mark),
//     a merge therefore also requires the incoming manifest to have
//     been signed LATER than the manifest the route's endpoint came
//     from (bundle.created_at, kept by the store beside the
//     commitment). An older one is reported and the route is left
//     exactly as it was: otherwise whoever holds a burned relay key
//     could hand a recipient the old public file and put the phone
//     back on that key. The very manifest the route is already on is a
//     no-op and is allowed.
//
//  5. A COMMITMENT IS STICKY. Once a route on the device is held to a
//     signed endpoint (or belongs to a RelayPack), nothing that carries
//     NO commitment for that route id may replace it. A bundle with no
//     relay_pack slot has profiles that no signature covers, so one
//     genuine bundle of that kind — same publisher, same route ids,
//     profiles rewritten by anyone, no key needed — would otherwise
//     turn authenticated routes into unauthenticated ones pointing
//     wherever the rewriter chose, with no prompt. The whole import is
//     refused (ReasonEndpointDowngrade) and the routes are left as
//     they were. The store enforces the same rule on its own
//     (core/trust SaveImport), for any State and any caller.
//
// Two members added for the optional add-ons ride beside `_endpoint`,
// never inside it, so that builds from before them skip them and keep
// the rest of the pack (proved by compat_old_test.go against a frozen
// copy of the earlier rules):
//
//   - `_standby` (bundle/standby.go): a second address of the relay.
//     Kept on the route when it may use one; a file's outbound may sit
//     at the open standby address. Malformed is absent, never a refusal.
//   - `_cdn_endpoint` (bundle/cdn_endpoint.go): a CDN-fronted route's
//     commitment, with its outbound wrapped in the profile. Same rules
//     1–4 with the CDN checker and merge (planCDNRoute); a version this
//     build cannot read costs that route, not the pack.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"daal/bundle-go/bundle"
)

// Reasons an import is refused by this file. They are part of the ABI:
// the UI maps each to plain-language copy.
const (
	// ReasonEndpointMismatch: an outbound disagrees with its route's
	// signed endpoint. The file was altered, or it was minted for a
	// relay that has since moved and was never re-signed.
	ReasonEndpointMismatch = "endpoint_mismatch"
	// ReasonEndpointUnauthenticated: an outbound with no signed
	// endpoint (a pack from before endpoint commitments, or one whose
	// commitment was never issued).
	ReasonEndpointUnauthenticated = "endpoint_unauthenticated"
	// ReasonEndpointMalformed: the signed commitment itself is unusable.
	ReasonEndpointMalformed = "endpoint_malformed"
	// ReasonNoCredentials: the file verifies and contains no personal
	// access for this device — it is the publisher's signed skeleton,
	// and this device holds nothing to merge it into.
	ReasonNoCredentials = "pack_has_no_credentials"
	// ReasonEndpointDowngrade: the file carries no signed endpoint for a
	// route this device already holds WITH one. Taking it would replace
	// a route that is checked against its publisher's signature by one
	// that is not (rule 5). Nothing was changed.
	ReasonEndpointDowngrade = "endpoint_downgrade"
	// ReasonPackIsOlder: the file verifies, carries no personal access,
	// and was signed before what this device already holds for the same
	// routes. Nothing was changed (rule 4).
	ReasonPackIsOlder = "pack_is_older"
)

// ErrEndpointDowngrade is the error behind ReasonEndpointDowngrade.
var ErrEndpointDowngrade = errors.New("importer: a route held to a signed endpoint cannot be replaced by one with no signed endpoint")

// Why a route in the pack did not become a route on the device.
const (
	// UnavailableNotOffered: the publisher's tool marked the route as
	// one this relay could not serve for this recipient.
	UnavailableNotOffered = "not_offered"
	// UnavailableNoCredentials: the file carries no credentials for the
	// route and the device holds none.
	UnavailableNoCredentials = "no_credentials"
	// UnavailableNeedsNewFile: the device holds credentials for the
	// route, but they cannot belong to the relay the publisher now
	// signs for (its key changed). The existing route is untouched.
	UnavailableNeedsNewFile = "needs_new_file"
	// UnavailableOlderThanDevice: the file carries no credentials for
	// the route, and what it signs for the route is older than what the
	// device already holds. The existing route is untouched (rule 4).
	UnavailableOlderThanDevice = "older_than_device"
	// UnavailableNeedsNewerApp: the publisher signed something about
	// this route that this build cannot read — a `_cdn_endpoint` of a
	// later version, or with a member this build does not know. The
	// member is signed, so this is a newer publisher, not tampering:
	// that one route is left out and the rest of the pack is used.
	UnavailableNeedsNewerApp = "needs_newer_app"
)

// UnavailableRoute is one manifest route that was not stored, and why.
type UnavailableRoute struct {
	RouteID string
	Family  string
	Reason  string
}

// DeviceRoute is what the device already holds for one route id.
type DeviceRoute struct {
	PublisherFingerprint string
	RelayPackID          string
	TransportFamily      string
	Profile              []byte
	// Endpoint is the signed commitment the route is held to, and
	// SignedAt the bundle.created_at of the manifest it came from
	// (RouteInput.Endpoint / RouteInput.SignedAt, as stored). A State
	// that cannot supply SignedAt gets no file-path merges (rule 4).
	Endpoint []byte
	SignedAt string
}

// DeviceRoutes is implemented by a State that can show the importer the
// route a device already holds. It is optional: a State without it
// simply never merges (every credential-less route is unavailable).
type DeviceRoutes interface {
	DeviceRoute(routeID string) (DeviceRoute, bool, error)
}

// CommittedRoutes is implemented by a State that can say whether the
// device already holds a route, under that id, that is bound to a
// signed endpoint commitment or belongs to a RelayPack — in ANY trust
// state: an expired or revoked committed route is still not something
// an unauthenticated one may take the place of. An error fails the
// import (the question could not be answered; fail closed).
type CommittedRoutes interface {
	RouteCommitted(routeID string) (bool, error)
}

// ErrRouteOwnerConflict: a route of the file would land on a route
// that belongs to another publisher on this device, or the file's relay
// pack id is already held by another publisher. Nothing is written; the
// import is refused (reason "publisher_key_changed", or
// ReasonPackHeldByOtherCard for a held pack) rather than guessed about.
var ErrRouteOwnerConflict = errors.New("importer: a route of this file belongs to another publisher on this device")

// ReasonPackHeldByOtherCard: the file's relay pack is held by the live
// routes of another publisher's card on this device. The import is
// refused as any ErrRouteOwnerConflict is (a label or a pack id is not
// proof of whose routes they are); the verdict names the card
// (Verdict.HeldBy) so the person can choose to remove it and add the
// file again.
const ReasonPackHeldByOtherCard = "pack_held_by_other_card"

// HeldBy names the card that holds a relay pack: a publisher and the
// label its routes are listed under (the card a person sees is keyed by
// both), and one of those routes' keys.
type HeldBy struct {
	PublisherID string
	Label       string
	RouteID     string
}

// PackHeldError is the ErrRouteOwnerConflict of a relay pack held by
// another publisher's card (ReasonPackHeldByOtherCard).
type PackHeldError struct {
	PackID string
	HeldBy HeldBy
}

func (e *PackHeldError) Error() string {
	return fmt.Sprintf("%v: relay pack %s is held by another publisher's routes", ErrRouteOwnerConflict, e.PackID)
}

func (e *PackHeldError) Unwrap() error { return ErrRouteOwnerConflict }

// heldBy is the card a refusal names, or nil.
func heldBy(err error) *HeldBy {
	var pe *PackHeldError
	if errors.As(err, &pe) {
		h := pe.HeldBy
		return &h
	}
	return nil
}

// RouteIDResolver is implemented by a State that keeps routes under
// device-side keys (core/trust route_ids.go): every RelayPack numbers its
// routes r1, r2, …, so two publishers' files cannot both be stored under
// the manifest ids. It maps each manifest id of a file signed by
// publisherFP (or, during a verified key rotation, still held under
// priorFP) to the key the route is or will be stored under. A conflict
// it cannot settle without guessing is ErrRouteOwnerConflict.
//
// Optional: a State without it stores routes under their manifest ids.
type RouteIDResolver interface {
	StoredRouteIDs(publisherFP, priorFP, relayPackID string, manifestIDs []string) (map[string]string, error)
}

// CardReplacer is implemented by a State that can put a file in place of
// the card that holds its relay pack (core/trust): StoredRouteIDs that
// does not count the live rows of the card replace as holding the pack.
// Any other card that holds it still refuses the file.
//
// Optional: a State without it cannot replace a card (ImportReplacing
// refuses).
type CardReplacer interface {
	StoredRouteIDsReplacing(publisherFP, priorFP, relayPackID string, manifestIDs []string, replace HeldBy) (map[string]string, error)
}

// planScope is what an import may do to routes the device already holds.
type planScope struct {
	// prior: the fingerprint of the publisher this one rotated from
	// (a verified rotation chain); "" otherwise.
	prior string
	// replace: the card the person chose to put this file in place of
	// (ImportReplacing); nil otherwise. Set only for a signer this
	// device trusts.
	replace *HeldBy
	// continuity: the caller holds a publisher-signed statement that
	// this pack replaces a pack the device holds (the freshness
	// document). It covers only the packs in governed: the pack the
	// document was fetched for. A held route of the same publisher in
	// any OTHER pack is merged only when the pack ids are equal.
	continuity bool
	governed   map[string]bool
}

// continuesFrom reports whether the scope's signed statement of
// succession covers a route held in heldPack.
func (s planScope) continuesFrom(heldPack string) bool {
	return s.continuity && heldPack != "" && s.governed[heldPack]
}

// plannedRoute is one route the import will store.
type plannedRoute struct {
	// storedID is the key the route is stored under on this device
	// (RouteIDResolver); route.ID is its id in the file.
	storedID string
	route    bundle.RouteManifestEntry
	profile  []byte
	endpoint []byte // the signed commitment, as JSON; nil for a non-RelayPack route
	// standby is the route's signed `_standby`, as JSON, when this
	// route may use one (bundle.StandbyForRoute); nil otherwise —
	// absent, malformed, shadowsocks, or a CDN-fronted route.
	standby []byte
	merged  bool
}

type routePlan struct {
	routes      []plannedRoute
	unavailable []UnavailableRoute
	merged      int
}

// planRoutes applies the rules above. scope.continuity says the caller
// has a publisher-signed statement that this pack REPLACES the one the
// device holds (the freshness document, which names the packs it
// supersedes), for the packs in scope.governed only; without it a merge
// additionally requires the pack ids to be equal, so a skeleton for one
// relay can never rewrite routes that belong to another relay of the
// same publisher.
//
// Every route is looked at under the key it is stored under on this
// device (RouteIDResolver), never under its bare manifest id: two
// relays' files both number their routes r1, r2, ….
func planRoutes(parsed *bundle.Bundle, st State, fingerprintHex string, scope planScope) (routePlan, string, error) {
	var plan routePlan
	seen := map[string]bool{}
	for _, r := range parsed.Manifest.Routes {
		if seen[r.ID] {
			return plan, "bundle_corrupted", fmt.Errorf("importer: route id %q appears twice in the manifest", r.ID)
		}
		seen[r.ID] = true
	}
	usable := bundle.UsableRoutes(parsed)
	packID := ""
	if parsed.Manifest.RelayPack != nil {
		packID = parsed.Manifest.RelayPack.RelayPackID
	}
	ids, reason, err := storedRouteIDs(st, fingerprintHex, scope.prior, packID, usable, scope.replace)
	if err != nil {
		return plan, reason, err
	}
	if parsed.Manifest.RelayPack == nil {
		// Not a RelayPack: no route carries a commitment, and the
		// profile bytes are covered by NO signature (sbp-v1 signs the
		// manifest, not the profiles), so whoever handles the file can
		// rewrite them. Such a route may be added; it may not REPLACE
		// one that is held to a signed endpoint (rule 5).
		committed, _ := st.(CommittedRoutes)
		for _, r := range usable {
			if committed != nil {
				held, err := committed.RouteCommitted(ids[r.ID])
				if err != nil {
					return plan, "lookup_failed", err
				}
				if held {
					return plan, ReasonEndpointDowngrade, errRoute(r.ID, ErrEndpointDowngrade)
				}
			}
			plan.routes = append(plan.routes, plannedRoute{storedID: ids[r.ID], route: r, profile: parsed.Profiles[r.ConfigPath]})
		}
		return plan, "", nil
	}
	device, _ := st.(DeviceRoutes)

	for _, r := range usable {
		profile := parsed.Profiles[r.ConfigPath]
		ep, epErr := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if epErr != nil && !errors.Is(epErr, bundle.ErrNoEndpoint) {
			return plan, ReasonEndpointMalformed, epErr
		}
		if bundle.HasCDNEndpoint(r.FamilySpecificConfig) {
			// A CDN-fronted route (bundle/cdn_endpoint.go). It carries
			// its commitment under its own member and NO `_endpoint`;
			// a route with both is a publisher error this build will
			// not guess about.
			if ep != nil {
				return plan, ReasonEndpointMalformed,
					errRoute(r.ID, errors.New("importer: a route carries both _endpoint and _cdn_endpoint"))
			}
			reason, err := planCDNRoute(&plan, r, ids[r.ID], profile, device, fingerprintHex, packID, scope, parsed.Manifest.Bundle.CreatedAt)
			if err != nil {
				return plan, reason, err
			}
			continue
		}
		var epJSON, sbJSON []byte
		if ep != nil {
			if err := ep.Validate(r.TransportFamily); err != nil {
				return plan, ReasonEndpointMalformed, err
			}
			epJSON = endpointJSON(r)
		}
		// `_standby` (bundle/standby.go): kept only when this route may
		// use it. Anything wrong with it is "no standby", never a
		// refusal — it can only widen what the route may dial.
		sb, sbErr := bundle.StandbyForRoute(r.TransportFamily, r.FamilySpecificConfig, ep)
		if sbErr == nil {
			sbJSON, _ = rawMember(r.FamilySpecificConfig, bundle.StandbyKey)
		}

		if bundle.ProfileOutboundType(profile) != "" {
			if ep == nil {
				return plan, ReasonEndpointUnauthenticated,
					errRoute(r.ID, bundle.ErrEndpointUnauthenticated)
			}
			// The amended endpoint rule: the committed server, or the
			// open standby. (A sealed standby needs a key, and no key
			// is held for a route being imported.)
			if err := bundle.CheckOutboundStandby(r.TransportFamily, ep, sb, nil, profile); err != nil {
				return plan, ReasonEndpointMismatch, errRoute(r.ID, err)
			}
			plan.routes = append(plan.routes, plannedRoute{storedID: ids[r.ID], route: r, profile: profile, endpoint: epJSON, standby: sbJSON})
			continue
		}

		// No outbound in this file for this route.
		reason := UnavailableNoCredentials
		if bundle.ProfileUnavailable(profile) {
			reason = UnavailableNotOffered
		}
		if ep != nil && device != nil {
			cur, ok, err := device.DeviceRoute(ids[r.ID])
			if err != nil {
				return plan, "lookup_failed", err
			}
			if ok && sameFingerprint(cur.PublisherFingerprint, fingerprintHex) &&
				cur.TransportFamily == r.TransportFamily &&
				((packID != "" && cur.RelayPackID == packID) || scope.continuesFrom(cur.RelayPackID)) &&
				bundle.ProfileOutboundType(cur.Profile) != "" {
				forward := succession(scope.continuesFrom(cur.RelayPackID), parsed.Manifest.Bundle.CreatedAt, epJSON, cur)
				var merged []byte
				mErr := errors.New("importer: not a later signing than the route holds")
				if forward == successionOK {
					merged, mErr = bundle.MergeEndpoint(r.TransportFamily, ep, cur.Profile)
				}
				if mErr == nil {
					plan.routes = append(plan.routes, plannedRoute{storedID: ids[r.ID], route: r, profile: merged, endpoint: epJSON, standby: sbJSON, merged: true})
					plan.merged++
					continue
				}
				reason = UnavailableNeedsNewFile
				if forward == successionOlder {
					reason = UnavailableOlderThanDevice
				}
			}
		}
		plan.unavailable = append(plan.unavailable, UnavailableRoute{
			RouteID: r.ID, Family: r.TransportFamily, Reason: reason,
		})
	}
	if len(plan.routes) == 0 {
		for _, u := range plan.unavailable {
			if u.Reason == UnavailableOlderThanDevice {
				return plan, ReasonPackIsOlder, errors.New("importer: this pack is older than what this device already holds")
			}
		}
		return plan, ReasonNoCredentials, errors.New("importer: this pack holds no route this device can connect with")
	}
	return plan, "", nil
}

// planCDNRoute is planRoutes for one route that carries a
// `_cdn_endpoint`. The same rules as a direct route, with the CDN
// commitment and its checker:
//
//   - a `_cdn_endpoint` this build cannot read: the route is
//     unavailable (needs_newer_app) and the pack goes on — it is signed,
//     so it is a newer publisher, not an altered file;
//   - an outbound in the file (wrapped under bundle.CDNOutboundKey, or
//     at the top of the profile) must match the commitment, or the
//     WHOLE pack is refused (endpoint_mismatch), exactly as for a direct
//     route; the unwrapped outbound is what is stored;
//   - no outbound: merged into the device's own CDN outbound for the
//     route under the same conditions as a direct merge, or reported.
func planCDNRoute(plan *routePlan, r bundle.RouteManifestEntry, storedID string, profile []byte, device DeviceRoutes,
	fingerprintHex, packID string, scope planScope, createdAt string) (string, error) {
	cep, err := bundle.ParseCDNEndpoint(r.TransportFamily, r.FamilySpecificConfig)
	if err != nil {
		plan.unavailable = append(plan.unavailable, UnavailableRoute{
			RouteID: r.ID, Family: r.TransportFamily, Reason: UnavailableNeedsNewerApp,
		})
		return "", nil
	}
	epJSON, _ := rawMember(r.FamilySpecificConfig, bundle.CDNEndpointKey)
	if ob, ok := bundle.CDNProfileOutbound(profile); ok {
		if err := bundle.CheckCDNOutbound(cep, ob); err != nil {
			return ReasonEndpointMismatch, errRoute(r.ID, err)
		}
		plan.routes = append(plan.routes, plannedRoute{storedID: storedID, route: r, profile: ob, endpoint: epJSON})
		return "", nil
	}
	reason := UnavailableNoCredentials
	if bundle.ProfileUnavailable(profile) {
		reason = UnavailableNotOffered
	}
	if device != nil {
		cur, ok, err := device.DeviceRoute(storedID)
		if err != nil {
			return "lookup_failed", err
		}
		if ok && sameFingerprint(cur.PublisherFingerprint, fingerprintHex) &&
			cur.TransportFamily == r.TransportFamily &&
			((packID != "" && cur.RelayPackID == packID) || scope.continuesFrom(cur.RelayPackID)) &&
			bundle.IsCDNCommitment(cur.Endpoint) &&
			bundle.ProfileOutboundType(cur.Profile) != "" {
			forward := succession(scope.continuesFrom(cur.RelayPackID), createdAt, epJSON, cur)
			var merged []byte
			mErr := errors.New("importer: not a later signing than the route holds")
			if forward == successionOK {
				merged, mErr = bundle.MergeCDNEndpoint(cep, cur.Profile)
			}
			if mErr == nil {
				plan.routes = append(plan.routes, plannedRoute{storedID: storedID, route: r, profile: merged, endpoint: epJSON, merged: true})
				plan.merged++
				return "", nil
			}
			reason = UnavailableNeedsNewFile
			if forward == successionOlder {
				reason = UnavailableOlderThanDevice
			}
		}
	}
	plan.unavailable = append(plan.unavailable, UnavailableRoute{
		RouteID: r.ID, Family: r.TransportFamily, Reason: reason,
	})
	return "", nil
}

// storedRouteIDs maps each usable route's manifest id to the key it is
// stored under (RouteIDResolver), or to itself when st cannot say. With
// replace, the live rows of that card do not hold the pack (CardReplacer).
func storedRouteIDs(st State, fingerprintHex, prior, packID string, usable []bundle.RouteManifestEntry, replace *HeldBy) (map[string]string, string, error) {
	ids := make(map[string]string, len(usable))
	mids := make([]string, 0, len(usable))
	for _, r := range usable {
		ids[r.ID] = r.ID
		mids = append(mids, r.ID)
	}
	var got map[string]string
	var err error
	if replace != nil {
		replacer, ok := st.(CardReplacer)
		if !ok {
			return nil, "lookup_failed", errors.New("importer: this device cannot replace a card")
		}
		got, err = replacer.StoredRouteIDsReplacing(fingerprintHex, prior, packID, mids, *replace)
	} else {
		resolver, ok := st.(RouteIDResolver)
		if !ok || len(mids) == 0 {
			return ids, "", nil
		}
		got, err = resolver.StoredRouteIDs(fingerprintHex, prior, packID, mids)
	}
	if heldBy(err) != nil {
		return nil, ReasonPackHeldByOtherCard, err
	}
	if errors.Is(err, ErrRouteOwnerConflict) {
		return nil, "publisher_key_changed", err
	}
	if err != nil {
		return nil, "lookup_failed", err
	}
	for _, mid := range mids {
		id := got[mid]
		if id == "" {
			return nil, "lookup_failed", fmt.Errorf("importer: no stored id for route %q", mid)
		}
		ids[mid] = id
	}
	return ids, "", nil
}

const (
	successionOK      = iota // the merge may go ahead
	successionOlder          // the incoming manifest is not later than the route's
	successionUnknown        // it cannot be shown either way
)

// succession is rule 4: may a credential-less route signed at
// incomingSignedAt, committing to incomingEndpoint, be merged into cur?
//
// continuity (the freshness path) is the publisher's own signed
// statement that this pack replaces the device's, ordered by the
// freshness sequence; it needs nothing from here. Otherwise the
// incoming manifest must be strictly later than the one cur's endpoint
// came from — or be that very manifest, which changes nothing. Anything
// that cannot be established fails closed: the route is left alone.
func succession(continuity bool, incomingSignedAt string, incomingEndpoint []byte, cur DeviceRoute) int {
	if continuity {
		return successionOK
	}
	incoming, err := time.Parse(time.RFC3339, incomingSignedAt)
	if err != nil {
		return successionUnknown
	}
	held, err := time.Parse(time.RFC3339, cur.SignedAt)
	if err != nil {
		return successionUnknown
	}
	switch {
	case incoming.After(held):
		return successionOK
	case incoming.Equal(held) && sameJSON(incomingEndpoint, cur.Endpoint):
		return successionOK
	default:
		return successionOlder
	}
}

// sameJSON reports whether two JSON values are the same value,
// whatever their whitespace.
func sameJSON(a, b []byte) bool {
	var ca, cb bytes.Buffer
	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return false
	}
	return ca.Len() > 0 && bytes.Equal(ca.Bytes(), cb.Bytes())
}

// endpointJSON returns the signed commitment as the JSON the publisher
// wrote, for the store to keep beside the route.
func endpointJSON(r bundle.RouteManifestEntry) []byte {
	raw, ok := rawMember(r.FamilySpecificConfig, bundle.EndpointKey)
	if !ok {
		return nil
	}
	return raw
}

type routeErr struct {
	id  string
	err error
}

func (e routeErr) Error() string { return "route " + e.id + ": " + e.err.Error() }
func (e routeErr) Unwrap() error { return e.err }

func errRoute(id string, err error) error { return routeErr{id: id, err: err} }

func sameFingerprint(a, b string) bool { return a != "" && equalHex(a, b) }
