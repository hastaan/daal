package relaypack

// endpoint.go — the publisher half of the signed endpoint commitment
// (bundle/go/bundle/endpoint.go has the format and the argument for it;
// specs/relaypack-v1.md "Endpoint commitment" is the contract).
//
// At bind-and-sign time the relay exists. Everything about each route
// that is not a per-recipient secret is therefore known, and this file
// turns it into the per-route `_endpoint` object that goes into the
// SIGNED manifest. What the recipient's client then refuses to do is
// dial anything else.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/mgmt"
	"daal/publisher/deploy/provider"
)

// EndpointMaterial is the relay-wide, non-secret connection material a
// commitment is built from. None of it identifies a recipient.
type EndpointMaterial struct {
	// Server is the address recipients dial.
	Server string
	// CoverSNI is the REALITY cover host. Empty means "relay
	// provisioned before per-relay cover hosts": the legacy constant
	// the renderer falls back to, so the commitment and the outbound
	// agree by construction.
	CoverSNI string
	// RealityPublicKey is the relay's REALITY x25519 public key.
	RealityPublicKey string
	// TLSSPKISHA256 pins the relay's data-plane TLS key (base64
	// SHA-256 of the leaf SubjectPublicKeyInfo).
	TLSSPKISHA256 string
	// TLSCertPEM is the relay's data-plane certificate. Used only to
	// derive TLSSPKISHA256 when that is empty.
	TLSCertPEM string
	// SSMethod / SSServerKey are the shadowsocks method and the
	// box-wide half of the key. The key is NOT written to the pack;
	// only its digest is.
	SSMethod    string
	SSServerKey string
	// SSServerKeySHA256 is bundle.SSServerKeyDigest of the box-wide
	// key, for a source that states the digest and not the key — the
	// relay's own identity (mgmt GET /identity). When set it is what
	// the endpoint carries and SSServerKey is not consulted.
	SSServerKeySHA256 string
	// HelloName is the name the pinned families present (the hello
	// switch, specs/relay-v1.7.0.md §5): the relay's site name when the
	// publisher turned it on, empty for the address. It is the
	// publisher's choice, never the relay's, so no source but the caller
	// sets it (Overlay and PreferRelay keep it as it is).
	HelloName string
}

// EndpointMaterialFromRecord reads what the OperatorRecord knows.
func EndpointMaterialFromRecord(rec *provider.OperatorRecord) EndpointMaterial {
	var m EndpointMaterial
	if rec == nil {
		return m
	}
	if rec.PublicIP != nil {
		m.Server = rec.PublicIP.String()
	}
	m.CoverSNI = rec.CoverSNI
	m.RealityPublicKey = rec.RealityPublicKey
	m.TLSSPKISHA256 = rec.TLSCertSHA256
	return m
}

// EndpointMaterialFromParams reads the relay-wide fields out of one
// recipient's connection parameters — the shape `users-provision`
// returns. Only the fields every recipient of the relay shares are
// taken; the per-recipient secrets beside them are ignored.
func EndpointMaterialFromParams(p ClientConnParams) EndpointMaterial {
	return EndpointMaterial{
		Server:           p.Server,
		CoverSNI:         p.CoverSNI,
		RealityPublicKey: p.RealityPublicKey,
		TLSSPKISHA256:    p.TLSCertSHA256,
		TLSCertPEM:       p.TLSCertPEM,
		SSMethod:         p.SSMethod,
		SSServerKey:      bundle.SSServerKey(p.SSPassword),
		HelloName:        p.HelloName,
	}
}

// Overlay returns m (the record's view) with every EMPTY field filled
// from live (the relay-wide fields of a reply the relay gave earlier).
//
// The record wins wherever it speaks, the cover host included. That is
// deliberate: the record is the one document every rotation verb
// rewrites (rotate-tls moves CoverSNI, assign-fip moves PublicIP), so it
// is current by construction, whereas a saved reply is a snapshot — a
// reply saved before an L2 still names the OLD cover host, and letting
// it win would sign an endpoint the relay no longer serves. The reply's
// job here is only to supply what the record has no field for.
func (m EndpointMaterial) Overlay(live EndpointMaterial) EndpointMaterial {
	out := m
	fill := func(dst *string, src string) {
		if strings.TrimSpace(*dst) == "" {
			*dst = src
		}
	}
	fill(&out.Server, live.Server)
	fill(&out.CoverSNI, live.CoverSNI)
	fill(&out.RealityPublicKey, live.RealityPublicKey)
	fill(&out.TLSSPKISHA256, live.TLSSPKISHA256)
	fill(&out.TLSCertPEM, live.TLSCertPEM)
	fill(&out.SSMethod, live.SSMethod)
	fill(&out.SSServerKey, live.SSServerKey)
	fill(&out.SSServerKeySHA256, live.SSServerKeySHA256)
	return out
}

// EndpointMaterialFromIdentity reads the relay's own statement of its
// identity (mgmt GET /identity). It carries no address: the relay does
// not know which address recipients dial (a floating IP is routed to it
// by the provider), so Server stays with the record.
func EndpointMaterialFromIdentity(id *mgmt.RelayIdentity) EndpointMaterial {
	if id == nil {
		return EndpointMaterial{}
	}
	return EndpointMaterial{
		CoverSNI:          id.CoverSNI,
		RealityPublicKey:  id.RealityPublicKey,
		TLSSPKISHA256:     id.TLSCertSHA256,
		SSMethod:          id.SSMethod,
		SSServerKeySHA256: id.SSServerKeySHA256,
	}
}

// PreferRelay returns m (the record's view) with every field the relay
// itself STATED replacing the record's.
//
// This is the opposite precedence to Overlay, for a different kind of
// source. Overlay's second argument is a reply somebody saved earlier —
// a snapshot, which the record outranks because every rotation verb
// rewrites the record. PreferRelay's argument is the relay answering
// "who are you" just before the signature: for the keys and the cover
// host there is no better authority than the box that holds them, and a
// record that disagrees with it (an SSH read that went stale, a
// rotate-tls whose record write was lost) is the one that is wrong.
//
// The address is the exception and stays the record's: see
// EndpointMaterialFromIdentity. A field the relay left empty is left
// alone, so a relay that does not serve a family takes nothing away.
func (m EndpointMaterial) PreferRelay(relay EndpointMaterial) EndpointMaterial {
	out := m
	take := func(dst *string, src string) {
		if strings.TrimSpace(src) != "" {
			*dst = src
		}
	}
	take(&out.CoverSNI, relay.CoverSNI)
	take(&out.RealityPublicKey, relay.RealityPublicKey)
	if strings.TrimSpace(relay.TLSSPKISHA256) != "" {
		out.TLSSPKISHA256 = relay.TLSSPKISHA256
		// A certificate from the older source can only have been there
		// to derive the pin the relay has now stated.
		out.TLSCertPEM = ""
	}
	if strings.TrimSpace(relay.SSServerKeySHA256) != "" || strings.TrimSpace(relay.SSServerKey) != "" {
		out.SSMethod = relay.SSMethod
		out.SSServerKey = relay.SSServerKey
		out.SSServerKeySHA256 = relay.SSServerKeySHA256
	}
	return out
}

// ErrNoEndpointMaterial is returned by BindAndSign when the record
// names routes Daal can serve and NOT ONE of them could be given a
// signed endpoint. Such a pack would be refused by every recipient, so
// it is not signed.
var ErrNoEndpointMaterial = errors.New(
	"relaypack: no route could be given a signed endpoint — the OperatorRecord carries neither " +
		"the relay's REALITY public key nor its TLS key pin; pass the relay's own connection " +
		"material (bind-and-sign --relay-identity <the relay's own identity>, or " +
		"--endpoint-creds <a users-provision reply>)")

// endpointFor builds one route's commitment. A nil endpoint with a
// reason means the material this family needs is missing: the route is
// signed WITHOUT a commitment, which the recipient's client treats as
// "cannot be made connectable", and the caller must say so out loud.
func endpointFor(family string, port int, m EndpointMaterial) (*bundle.Endpoint, string) {
	if !bundle.EndpointFamilySupported(family) {
		return nil, "no endpoint rule for this family"
	}
	server := strings.TrimSpace(m.Server)
	if server == "" {
		return nil, "the relay's address is unknown"
	}
	ep := &bundle.Endpoint{V: bundle.EndpointVersion, Server: server, Port: port}
	switch family {
	case string(bundle.TransportVLESSReality):
		if m.RealityPublicKey == "" {
			return nil, "the relay's REALITY public key is unknown"
		}
		ep.RealityPublicKey = strings.TrimSpace(m.RealityPublicKey)
		// The same fallback the renderer applies, so the two agree.
		ep.ServerName = ClientConnParams{CoverSNI: m.CoverSNI}.coverSNI()
	case string(bundle.TransportShadowsocks):
		digest := strings.TrimSpace(m.SSServerKeySHA256)
		if digest == "" && m.SSServerKey != "" {
			digest = bundle.SSServerKeyDigest(m.SSServerKey)
		}
		if m.SSMethod == "" || digest == "" {
			return nil, "the relay's shadowsocks method and server key are unknown " +
				"(the relay makes that key together with its first recipient; sign again after adding one)"
		}
		ep.SSMethod = m.SSMethod
		ep.SSServerKeySHA256 = digest
	default:
		pin := strings.TrimSpace(m.TLSSPKISHA256)
		if pin == "" && m.TLSCertPEM != "" {
			if p, err := bundle.SPKIPinFromCertPEM(m.TLSCertPEM); err == nil {
				pin = p
			}
		}
		if pin == "" {
			return nil, "the relay's TLS key pin is unknown"
		}
		ep.TLSSPKISHA256 = pin
		if family != string(bundle.TransportNaive) {
			// The pinned families are minted with the hello name as the
			// TLS name (pinnedTLSOpts, ClientConnParams.helloName): the
			// site name when the switch is on, else the address. Commit
			// to it so a rewritten SNI is refused too. Old phones merge
			// this member and refuse an outbound that differs
			// (bundle/go/importer/compat_hello_test.go).
			ep.ServerName = server
			if h := strings.TrimSpace(m.HelloName); h != "" {
				ep.ServerName = h
			}
		}
	}
	if err := ep.Validate(family); err != nil {
		return nil, err.Error()
	}
	return ep, ""
}

// UncommittedWarning is the operator-facing sentence for one route that
// was signed without an endpoint.
func UncommittedWarning(s SkippedRoute) string {
	return fmt.Sprintf("route %s (%s) was signed WITHOUT an endpoint and no recipient can connect on it: %s",
		s.RouteID, s.Family, s.Reason)
}

// EndpointFor is endpointFor for callers outside this package that
// build signed packs by hand (the test-vector generator). A nil
// endpoint comes with the reason.
func EndpointFor(family string, port int, m EndpointMaterial) (*bundle.Endpoint, string) {
	return endpointFor(family, port, m)
}

// CommittedIdentity is the relay identity a signed pack commits its
// routes to, in the vocabulary the relay uses for the same values
// (mgmt.RelayIdentity, the users-provision reply). Nothing in it is a
// secret: all of it is in the signed manifest, which is published.
type CommittedIdentity struct {
	// Server is the address the routes dial.
	Server string `json:"server"`
	// CoverSNI is the REALITY cover host ("" when no vless-reality
	// route was committed).
	CoverSNI         string `json:"cover_sni"`
	RealityPublicKey string `json:"reality_public_key"`
	// TLSCertSHA256 is the data-plane SPKI pin.
	TLSCertSHA256     string `json:"tls_cert_sha256"`
	SSMethod          string `json:"ss_method"`
	SSServerKeySHA256 string `json:"ss_server_key_sha256"`
	// Families lists every family that has a signed endpoint, sorted.
	Families []string `json:"families"`
}

// committedIdentity reads the identity back out of the routes that are
// about to be signed — what the pack says, not what the signer meant.
func committedIdentity(routes []bundle.RouteManifestEntry) CommittedIdentity {
	out := CommittedIdentity{Families: []string{}}
	seen := map[string]bool{}
	for _, r := range routes {
		ep, err := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if err != nil || ep == nil {
			continue
		}
		if !seen[r.TransportFamily] {
			seen[r.TransportFamily] = true
			out.Families = append(out.Families, r.TransportFamily)
		}
		if out.Server == "" {
			out.Server = ep.Server
		}
		if ep.RealityPublicKey != "" {
			out.RealityPublicKey = ep.RealityPublicKey
			out.CoverSNI = ep.ServerName
		}
		if ep.TLSSPKISHA256 != "" {
			out.TLSCertSHA256 = ep.TLSSPKISHA256
		}
		if ep.SSServerKeySHA256 != "" {
			out.SSMethod = ep.SSMethod
			out.SSServerKeySHA256 = ep.SSServerKeySHA256
		}
	}
	sort.Strings(out.Families)
	return out
}

// ---------------------------------------------------------------------
// The standby address (`_standby`, specs/relaypack-v1.md "`_standby`
// key"; docs/optional-addons-plan.md §1).
//
// A relay with a standby address answers on a second Floating IPv4 on
// the same ports with the same keys. Every route of the pack except
// shadowsocks carries one `_standby` member beside `_endpoint`: either a
// commitment to the address (sealed, the default) or the address itself
// (open). The commitment is what lets a 16-byte key, sent later by any
// means, move recipients without a new signature: the key either
// matches what the publisher already signed or it matches nothing.
//
// Publisher side only. The format and the recipient half (parse,
// match, the dial-time variant) are bundle/go/bundle/standby.go and
// core.

// StandbyKey is the reserved family_specific_config key. The format
// (parse, commitment, key text) is bundle/go/bundle/standby.go; this
// file only decides what a publisher signs.
const StandbyKey = bundle.StandbyKey

// ErrBadStandby is returned for a record whose standby cannot be
// signed. The pack is not signed: a publisher who rented a standby and
// gets a pack without it would believe recipients can be moved to it.
var ErrBadStandby = errors.New("relaypack: the record's standby address cannot be signed")

// StandbyKeyText is the key for a standby, in its text form. It is what
// "Switch to standby" shows and what a person types.
func StandbyKeyText(sb *provider.StandbyAddress) (string, error) {
	key, err := standbyKeyOf(sb)
	if err != nil {
		return "", err
	}
	return key.Text(), nil
}

// standbyKeyOf is salt ‖ ipv4 for the record's standby.
func standbyKeyOf(sb *provider.StandbyAddress) (bundle.StandbyKeyBytes, error) {
	var k bundle.StandbyKeyBytes
	if sb == nil {
		return k, fmt.Errorf("%w: the record has no standby", ErrBadStandby)
	}
	salt, err := base64.StdEncoding.DecodeString(sb.Salt)
	if err != nil || len(salt) != bundle.StandbySaltLen {
		return k, fmt.Errorf("%w: the salt is not %d bytes of base64", ErrBadStandby, bundle.StandbySaltLen)
	}
	addr, ok := standbyPublicV4(sb.IP)
	if !ok {
		return k, fmt.Errorf("%w: %v is not a public IPv4 address", ErrBadStandby, sb.IP)
	}
	copy(k[:bundle.StandbySaltLen], salt)
	copy(k[bundle.StandbySaltLen:], net.ParseIP(addr).To4())
	return k, nil
}

// NewStandbySalt draws a fresh salt, base64 for the record.
func NewStandbySalt() (string, error) {
	var b [bundle.StandbySaltLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b[:]), nil
}

// standbyPublicV4 is the spec's address rule (bundle.StandbyAddressOK)
// for a net.IP, returning the canonical dotted quad.
func standbyPublicV4(ip net.IP) (string, bool) {
	v4 := ip.To4()
	if v4 == nil {
		return "", false
	}
	addr := v4.String()
	return addr, bundle.StandbyAddressOK(addr)
}

// StandbyCommitmentFor builds the `_standby` member for a standby, for
// a route whose endpoint dials endpointServer. Nil with a nil error:
// there is no standby.
func StandbyCommitmentFor(sb *provider.StandbyAddress, endpointServer string) (*bundle.Standby, error) {
	if sb == nil {
		return nil, nil
	}
	addr, ok := standbyPublicV4(sb.IP)
	if !ok {
		return nil, fmt.Errorf("%w: %v is not a public IPv4 address", ErrBadStandby, sb.IP)
	}
	if addr == strings.TrimSpace(endpointServer) {
		return nil, fmt.Errorf("%w: the standby is the address recipients already dial (%s)", ErrBadStandby, addr)
	}
	switch sb.Mode {
	case provider.StandbySealed, "":
		key, err := standbyKeyOf(sb)
		if err != nil {
			return nil, err
		}
		c := bundle.SealedStandby(key)
		return &c, nil
	case provider.StandbyOpen:
		c := bundle.OpenStandby(addr)
		return &c, nil
	default:
		return nil, fmt.Errorf("%w: unknown mode %q", ErrBadStandby, sb.Mode)
	}
}

// standbyEligible reports whether a route may carry `_standby`: it has
// a signed endpoint that dials an IPv4 address, it is not shadowsocks
// (no server authentication independent of the shared key, so a stale
// standby could hand a stranger the traffic), and it is not fronted by
// a CDN (whose endpoint is a hostname, not this relay's address).
func standbyEligible(route bundle.RouteManifestEntry, fc map[string]any) (string, bool) {
	if route.TransportFamily == string(bundle.TransportShadowsocks) {
		return "", false
	}
	ep, err := bundle.ParseEndpoint(route.FamilySpecificConfig)
	if err != nil || ep == nil {
		return "", false
	}
	if net.ParseIP(ep.Server).To4() == nil {
		return "", false
	}
	if rp, ok := fc["_relaypack"].(map[string]any); ok {
		if mode, _ := rp["exposure_mode"].(string); mode == "cdn_fronted" {
			return "", false
		}
	}
	return ep.Server, true
}

// setStandby writes `_standby` into every eligible route (and the
// matching profile, which starts as the same bytes). A record without a
// standby leaves the pack exactly as before. Kept out of
// renderCandidates for the same reason setReportTo is.
//
// A relay none of whose routes is eligible signs without it rather than
// failing: refusing would stop every later signature of that relay.
// `standby add` refuses such a relay before anything is rented
// (StandbyEligibleRecord).
func (r *renderedCandidates) setStandby(sb *provider.StandbyAddress) error {
	if sb == nil {
		return nil
	}
	for i := range r.routes {
		fc := map[string]any{}
		if err := json.Unmarshal(r.routes[i].FamilySpecificConfig, &fc); err != nil {
			return fmt.Errorf("route %s: family_specific_config: %w", r.routes[i].ID, err)
		}
		server, ok := standbyEligible(r.routes[i], fc)
		if !ok {
			continue
		}
		c, err := StandbyCommitmentFor(sb, server)
		if err != nil {
			return err
		}
		fc[StandbyKey] = c
		b, err := json.Marshal(fc)
		if err != nil {
			return fmt.Errorf("route %s: marshal family_specific_config: %w", r.routes[i].ID, err)
		}
		r.routes[i].FamilySpecificConfig = b
		r.profiles[r.routes[i].ConfigPath] = b
	}
	return nil
}

// StandbyEligibleRecord reports whether any candidate of rec could
// carry `_standby`: a direct (not CDN-fronted) route of a family other
// than shadowsocks. Checked before a standby is rented, so nobody pays
// for an address no pack can name.
func StandbyEligibleRecord(rec *provider.OperatorRecord) bool {
	if rec == nil {
		return false
	}
	for _, c := range rec.Candidates {
		fam := normaliseFamily(c.Family)
		if fam == string(bundle.TransportShadowsocks) || c.ExposureMode == "cdn_fronted" {
			continue
		}
		if bundle.EndpointFamilySupported(fam) {
			return true
		}
	}
	return false
}
