package relaypack

// client_pack.go — FRP-14 Tier-2: rewrite a signed operator `.sbp`'s
// per-route profiles with real client sing-box outbounds for one
// recipient, WITHOUT re-signing.
//
// Profile BYTES are not covered by the manifest signature, which is
// what lets this file replace `profiles/<id>.json` per recipient and
// re-emit the bundle with the original manifest bytes + signature.
//
// That used to read "so we can swap them freely", and it was the hole:
// so could anybody else, and an age envelope addressed to a public key
// is confidentiality, not authentication. What a profile may SAY is now
// bounded by the manifest: each route's signed family_specific_config
// carries an `_endpoint` commitment (endpoint.go) and the recipient's
// client refuses any outbound that disagrees with it on server, port or
// server-authentication material. Only the per-recipient credentials
// are free — and a wrong credential can only fail to connect.
//
// This file therefore checks its own output against the commitment
// before writing it. A pack that would be refused on arrival is an
// error here, where the operator is watching.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/relayports"
)

// ErrStaleSignedPack is returned when a rendered outbound disagrees
// with the endpoint the input pack was SIGNED for: the relay has moved
// (address, cover host, key) since bind-and-sign ran. Minting anyway
// would produce a file every recipient's client refuses.
var ErrStaleSignedPack = errors.New(
	"the signed pack no longer describes this relay — run bind-and-sign again, then mint from its output")

// SkippedRoute records one route this rewrite could not make
// connectable, and why. Returned rather than swallowed: the operator
// has to be told, because the recipient's pack really is one tier
// smaller than the manifest claims.
type SkippedRoute struct {
	RouteID string
	Family  string
	Reason  string
}

// unavailableMarkerKey is stamped into a skipped route's profile.
//
// The manifest is SIGNED and re-emitted verbatim, so a route cannot be
// removed here — only its profile can be replaced. The marker leaves
// the profile without an outbound `type`, which is what makes the route
// fail closed at set-route on the client instead of dialling something
// wrong, and it names the family and reason so a human opening the pack
// (or a support conversation) gets the answer immediately rather than
// "outbound type missing".
const unavailableMarkerKey = bundle.UnavailableMarkerKey

// RewriteProfilesForRecipient parses a signed operator `.sbp`, replaces
// each route's profile with a concrete client outbound built from
// `params` + the route's family/port, and re-emits the `.sbp` with the
// original manifest and signature.
//
// DEGRADES PER ROUTE, FAILS ONLY WHEN NOTHING RENDERS — the Wave-5
// repair. This used to return the FIRST renderer error, which meant one
// absent credential cost the recipient the entire pack. That is not
// hypothetical: a relay whose toolbox profile enabled tuic (or
// shadowsocks, or anytls) but whose pinned `daal-relay-mgmt` artifact
// predates the family reports the credential empty — the deliberate
// fail-closed signal described in mgmt/users.go — and the old code
// turned that signal into "no recipient can be added to this relay at
// all", losing vless-reality, hysteria2, naive and websocket-tls with
// it. The blast radius of the old behaviour was strictly worse than the
// problem it was protecting against.
//
// So: a route whose credential is missing is SKIPPED and reported; the
// routes that can be rendered are rendered. A pack with zero renderable
// routes is still an error, because that pack is not a pack.
//
// The skipped list is not decoration. Callers MUST surface it — an
// operator who is not told has shipped a pack one tier smaller than the
// one they think they shipped, which is the same silent-shrink failure
// this wave spent a lane removing elsewhere.
func RewriteProfilesForRecipient(sbp []byte, params ClientConnParams) ([]byte, []SkippedRoute, error) {
	return RewriteProfilesForRecipientWithSecret(sbp, params, nil)
}

// RewriteProfilesForRecipientWithSecret is RewriteProfilesForRecipient
// that also writes the audience's update secret (specs/update-ladder-v2.md
// §2) as the archive member bundle.UpdateSecretPath: beside the
// per-recipient profiles, outside the signed manifest. For a person's
// file the caller then seals the whole archive to them (`.sbpx`), so the
// secret is in the encrypted half; the Everyone file carries only the
// Everyone audience's secret (the CLI refuses anything else for it).
//
// secret nil: no member. Either way any member of that name already in
// the INPUT is dropped, so a secret can never ride from one file into
// another through a reused input pack. (users-pack-sbpx without
// --creds-file does not come through here; it refuses an input that
// carries the member instead.)
func RewriteProfilesForRecipientWithSecret(sbp []byte, params ClientConnParams, secret *bundle.UpdateSecret) ([]byte, []SkippedRoute, error) {
	return RewriteProfilesForRecipientWithMembers(sbp, params, secret, nil)
}

// RewriteProfilesForRecipientWithMembers is RewriteProfilesForRecipientWithSecret
// that also writes the carriers member (specs/update-ladder-v2.md §4.5)
// as bundle.UpdateCarriersPath: WHERE the person's phone reads update
// notes (the git repository, the DNS zone). Like the secret it sits
// outside the signed manifest, in the per-recipient half; the caller
// seals the archive to the person. carriers nil: no member. Either way
// any member of that name already in the INPUT is dropped.
func RewriteProfilesForRecipientWithMembers(sbp []byte, params ClientConnParams, secret *bundle.UpdateSecret, carriers *bundle.UpdateCarriers) ([]byte, []SkippedRoute, error) {
	return RewriteProfilesForRecipientWithFieldTest(sbp, params, secret, carriers, nil)
}

// RewriteProfilesForRecipientWithFieldTest is RewriteProfilesForRecipientWithMembers
// that also writes a tester member (specs/field-test-v1.md §1.2, §7.7)
// as bundle.FieldTestMemberPath: the field-test report address, the
// inbox URL, the tester's slot and its upload token. Like the secret it
// sits outside the signed manifest, in the per-recipient half, and only
// a PERSON's file carries one (the caller seals the archive to them;
// users-pack-sbp refuses it for the Everyone file). member nil: no
// member. Either way any member of that name already in the INPUT is
// dropped first, so a member never rides from one file into another —
// through every wrapper above, the Everyone file's included.
func RewriteProfilesForRecipientWithFieldTest(sbp []byte, params ClientConnParams, secret *bundle.UpdateSecret, carriers *bundle.UpdateCarriers, member *bundle.FieldTestMember) ([]byte, []SkippedRoute, error) {
	b, err := bundle.ParseSBP(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		return nil, nil, fmt.Errorf("rewrite: parse sbp: %w", err)
	}

	// Read every raw archive member so all side-files (manifest.sig,
	// publisher.pub, revocation.json, trust/*.json, cell/*, …) are
	// preserved verbatim. manifest.json is re-emitted by
	// BuildUnsignedBundle from b.Manifest, so we drop it here.
	files, err := rawArchiveFiles(sbp)
	if err != nil {
		return nil, nil, fmt.Errorf("rewrite: read archive: %w", err)
	}
	delete(files, "manifest.json")
	delete(files, bundle.FieldTestMemberPath)
	if member != nil {
		m, err := bundle.MarshalFieldTestMember(*member)
		if err != nil {
			// The error names the rule, never a value.
			return nil, nil, fmt.Errorf("rewrite: field-test member: %w", err)
		}
		files[bundle.FieldTestMemberPath] = m
	}
	delete(files, bundle.UpdateSecretPath)
	if secret != nil {
		member, err := bundle.MarshalUpdateSecret(*secret)
		if err != nil {
			return nil, nil, fmt.Errorf("rewrite: update secret: %w", err)
		}
		files[bundle.UpdateSecretPath] = member
	}
	delete(files, bundle.UpdateCarriersPath)
	if carriers != nil {
		member, err := bundle.MarshalUpdateCarriers(*carriers)
		if err != nil {
			return nil, nil, fmt.Errorf("rewrite: update carriers: %w", err)
		}
		files[bundle.UpdateCarriersPath] = member
	}

	var skipped []SkippedRoute
	rendered := 0
	for _, route := range b.Manifest.Routes {
		if bundle.HasCDNEndpoint(route.FamilySpecificConfig) {
			// The way in through Cloudflare: committed by
			// `_cdn_endpoint`, never `_endpoint`, and its outbound is
			// wrapped so builds that predate it skip this one route.
			prof, err := cdnProfileForRecipient(route, params)
			if err != nil {
				skipped = append(skipped, SkippedRoute{RouteID: route.ID, Family: route.TransportFamily, Reason: err.Error()})
				files[route.ConfigPath] = markUnavailable(b.Profiles[route.ConfigPath], route.TransportFamily, err)
				continue
			}
			files[route.ConfigPath] = prof
			rendered++
			continue
		}
		port := portFromProfile(b.Profiles[route.ConfigPath])
		if port == 0 {
			port = defaultClientPort(route.TransportFamily)
		}
		ob, err := ClientOutboundForFamily(route.TransportFamily, port, withSignedHello(route, params))
		if err != nil {
			skipped = append(skipped, SkippedRoute{
				RouteID: route.ID,
				Family:  route.TransportFamily,
				Reason:  err.Error(),
			})
			files[route.ConfigPath] = markUnavailable(
				b.Profiles[route.ConfigPath], route.TransportFamily, err)
			continue
		}
		// The route's signed endpoint decides whether this outbound can
		// ever be used. No commitment: the recipient's client will not
		// accept an outbound for the route, so it is dropped and
		// reported like any other route that cannot be made connectable.
		ep, epErr := bundle.ParseEndpoint(route.FamilySpecificConfig)
		if errors.Is(epErr, bundle.ErrNoEndpoint) {
			cause := errors.New("the signed pack carries no endpoint for this route " +
				"(bind-and-sign did not have the relay's connection material for it)")
			skipped = append(skipped, SkippedRoute{RouteID: route.ID, Family: route.TransportFamily, Reason: cause.Error()})
			files[route.ConfigPath] = markUnavailable(b.Profiles[route.ConfigPath], route.TransportFamily, cause)
			continue
		}
		if epErr != nil {
			return nil, skipped, fmt.Errorf("rewrite: route %s: %w", route.ID, epErr)
		}
		if err := bundle.CheckOutbound(route.TransportFamily, ep, ob); err != nil {
			return nil, skipped, fmt.Errorf("rewrite: route %s (%s): %w (%v)",
				route.ID, route.TransportFamily, ErrStaleSignedPack, err)
		}
		files[route.ConfigPath] = ob
		rendered++
	}
	if rendered == 0 {
		return nil, skipped, fmt.Errorf(
			"rewrite: not one of the %d route(s) in this pack could be made connectable "+
				"(first: %s); check the relay's creds payload and its daal-relay-mgmt artifact pin",
			len(b.Manifest.Routes), firstReason(skipped))
	}

	// Re-emit with the ORIGINAL manifest. Profile bytes are not signed,
	// so the signature (carried in files["manifest.sig"]) stays valid;
	// the manifest re-marshals canonically to the same bytes it was
	// signed over.
	out, err := bundle.BuildUnsignedBundle(b.Manifest, files)
	if err != nil {
		return nil, skipped, fmt.Errorf("rewrite: rebuild sbp: %w", err)
	}
	return out, skipped, nil
}

// cdnProfileForRecipient is the profile of a CDN-fronted route for one
// recipient: bundle.ParseCDNEndpoint → CDNClientOutbound (which holds
// the outbound to bundle.CheckCDNOutbound) → bundle.WrapCDNOutbound.
//
// Every failure SKIPS the route (and is reported), never the pack: a
// commitment this minter cannot read is a newer publisher's shape, and
// a relay whose door path is unknown here simply cannot be reached
// through Cloudflare by this file — the direct routes are unaffected.
// A route marked cdn_fronted that is not websocket-tls, or not
// cdn_fronted while it carries `_cdn_endpoint`, is the signing check's
// to refuse (RP026); here it fails ParseCDNEndpoint or the exposure
// check and is skipped.
func cdnProfileForRecipient(route bundle.RouteManifestEntry, params ClientConnParams) ([]byte, error) {
	if mode := exposureMode(route.FamilySpecificConfig); mode != "cdn_fronted" {
		return nil, fmt.Errorf("a route carrying _cdn_endpoint is %q, not cdn_fronted", mode)
	}
	ep, err := bundle.ParseCDNEndpoint(route.TransportFamily, route.FamilySpecificConfig)
	if err != nil {
		return nil, fmt.Errorf("the signed way in through Cloudflare is not one this minter can read: %w", err)
	}
	ob, err := CDNClientOutbound(ep, params)
	if err != nil {
		return nil, err
	}
	return bundle.WrapCDNOutbound(ob)
}

// exposureMode reads `_relaypack.exposure_mode` ("" when absent).
func exposureMode(fsc json.RawMessage) string {
	var m struct {
		RP struct {
			ExposureMode string `json:"exposure_mode"`
		} `json:"_relaypack"`
	}
	if json.Unmarshal(fsc, &m) != nil {
		return ""
	}
	return m.RP.ExposureMode
}

// markUnavailable returns the profile bytes for a route that could not
// be rendered: the original family-specific config (so `port` and
// `_relaypack` survive for anything that reads them) plus a marker
// naming the family and the reason. Deliberately still carries NO
// outbound `type`, so the client refuses the route rather than dialling
// a half-built one.
func markUnavailable(orig []byte, family string, cause error) []byte {
	doc := map[string]any{}
	if len(orig) > 0 {
		_ = json.Unmarshal(orig, &doc)
	}
	doc[unavailableMarkerKey] = map[string]any{
		"family": family,
		"reason": cause.Error(),
	}
	out, err := json.Marshal(doc)
	if err != nil {
		// Cannot happen for a map of strings; if it somehow does, an
		// empty object is still type-less and still fails closed.
		return []byte(`{"` + unavailableMarkerKey + `":{"family":"` + family + `"}}`)
	}
	return out
}

func firstReason(s []SkippedRoute) string {
	if len(s) == 0 {
		return "no reason recorded"
	}
	return s[0].Family + ": " + s[0].Reason
}

// rawArchiveFiles returns every zip member of the .sbp as name→bytes.
func rawArchiveFiles(sbp []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		out[f.Name] = data
	}
	return out, nil
}

// portFromProfile extracts the "port" field from a metadata-style
// profile ({"port":443,"_relaypack":{…}}); 0 if absent/unparseable.
func portFromProfile(profile []byte) int {
	if len(profile) == 0 {
		return 0
	}
	var m struct {
		Port int `json:"port"`
	}
	if json.Unmarshal(profile, &m) != nil {
		return 0
	}
	return m.Port
}

// defaultClientPort is the fallback when a pack's profile metadata
// carries no explicit "port". It defers to relayports, which is the one
// place a family's port is decided — the old hard-coded 443 was right
// for every family that existed then and silently wrong for tuic, whose
// inbound moved to 8443/udp when BUG-14 was fixed (443/udp is
// hysteria2's; two UDP inbounds on one port is a relay that does not
// boot). A fallback that disagrees with the box is a route that mints
// and cannot be dialled.
func defaultClientPort(family string) int {
	return relayports.For(family).Port
}

// withSignedHello returns params with HelloName set from the route's
// signed endpoint, whatever the caller passed. The hello switch is signed
// into the endpoint at bind time, and CheckOutbound refuses any outbound
// that presents another name. So for a switched family the signature
// decides: a signed hostname is presented, a signed address (or no
// name) clears HelloName and the address is presented. A caller's
// --hello-name that disagrees with the pack (the wizard's record and the
// last signature can differ for a while) would otherwise fail the whole
// pack as stale and leave the publisher unable to hand out files. Only a
// signed value is ever copied, so nothing unsigned gets through. An
// endpoint that cannot be read leaves params as they are; CheckOutbound
// then judges the outbound as before.
func withSignedHello(route bundle.RouteManifestEntry, params ClientConnParams) ClientConnParams {
	if !helloSwitched(route.TransportFamily) {
		return params
	}
	ep, err := bundle.ParseEndpoint(route.FamilySpecificConfig)
	if err != nil || ep == nil {
		return params
	}
	name := strings.TrimSpace(ep.ServerName)
	if name == "" || net.ParseIP(strings.Trim(name, "[]")) != nil {
		params.HelloName = ""
		return params
	}
	params.HelloName = name
	return params
}

// helloSwitched names the families whose TLS name is the hello switch.
// naive derives its name from the certificate; REALITY presents the
// cover host; shadowsocks has no TLS.
func helloSwitched(family string) bool {
	switch family {
	case string(bundle.TransportWebSocketTLS), string(bundle.TransportHysteria2),
		string(bundle.TransportAnyTLS), string(bundle.TransportTUIC):
		return true
	}
	return false
}
