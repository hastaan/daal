package mgmt

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"daal/publisher/deploy/provider"
	"daal/publisher/deploy/sni"
)

// OpIdentity is the token op for GET /identity. Mirrors identityOp in
// cmd/daal-relay-mgmt.
const OpIdentity = "identity"

// IdentityVersion is the /identity reply shape this client understands.
// Mirrors identityVersion in cmd/daal-relay-mgmt.
const IdentityVersion = 1

// ErrIdentityUnsupported means the relay's management service predates
// GET /identity (it answered 404 or 405). It is an ANSWER, not a
// failure: the caller falls back to the older sources of the same
// material (the OperatorRecord, a users-provision reply). A relay that
// refuses the token, or a network error, is never this.
var ErrIdentityUnsupported = errors.New("mgmt: relay predates GET /identity")

// RelayIdentityFamily is one transport family the relay serves.
type RelayIdentityFamily struct {
	Family    string `json:"family"`
	Port      int    `json:"port"`
	Listening bool   `json:"listening"`
}

// RelayIdentity is the relay's own statement of its public connection
// identity — what a signed endpoint commits a route to
// (specs/daal-relay-mgmt-v1.md §4.9, specs/relaypack-v1.md "Endpoint
// commitment"). None of it is a secret and none of it names a
// recipient.
//
// Every field the box sends and a signer reads MUST be declared here:
// encoding/json drops unknown keys silently, and a value lost in this
// struct is a route signed without an endpoint.
type RelayIdentity struct {
	IdentityVersion int `json:"identity_version"`
	// RealityPublicKey is the REALITY x25519 public key (base64).
	RealityPublicKey string `json:"reality_public_key,omitempty"`
	// TLSCertSHA256 is the base64 SHA-256 of the data-plane
	// certificate's SubjectPublicKeyInfo — the pin.
	TLSCertSHA256 string `json:"tls_cert_sha256,omitempty"`
	// CoverSNI is the REALITY cover host the relay serves right now.
	CoverSNI string `json:"cover_sni,omitempty"`
	// SSMethod / SSServerKeySHA256: the shadowsocks method and
	// bundle.SSServerKeyDigest of the box-wide key. The key itself is
	// not sent.
	SSMethod          string `json:"ss_method,omitempty"`
	SSServerKeySHA256 string `json:"ss_server_key_sha256,omitempty"`
	// Families is every family the relay serves, with its port.
	Families []RelayIdentityFamily `json:"families"`
	// PendingFamilies names served families whose identity material
	// does not exist yet (shadowsocks before the first recipient). A
	// pack signed now cannot commit those routes; sign again when the
	// list is empty.
	PendingFamilies []string `json:"pending_families"`
	GeneratedAtUnix int64    `json:"generated_at_unix"`

	// Wave 3 members (specs/relay-v1.7.0.md §4). All optional: a
	// relay-v1.6.0 or older relay sends none of them, and an older
	// helper ignores them. None of them is part of what is signed, and
	// none triggers a re-sign by itself.

	// RelayRelease is the relay's release tag ("relay-v1.7.0"), or
	// "tree" for a build from the source tree. Empty means relay-v1.6.0
	// or older.
	RelayRelease string `json:"relay_release,omitempty"`
	// SiteName is /etc/daal/site-name on the relay; empty for a relay
	// built without one.
	SiteName string `json:"site_name,omitempty"`
	// TLSCertNotAfterUnix is the NotAfter of the data-plane certificate
	// the relay serves; 0 when not stated.
	TLSCertNotAfterUnix int64 `json:"tls_cert_not_after_unix,omitempty"`
	// RenewsCert is true when the relay renews that certificate itself.
	// false (absent) means it never does.
	RenewsCert bool `json:"renews_cert,omitempty"`

	// relay-v1.7.1 members (F18, specs/relay-v1.7.1.md). Optional like the
	// wave 3 ones, and not part of what is signed. Absent means a
	// relay-v1.7.0 or older relay that does not state them ("not
	// stated"), or a relay with no bound address.

	// BoundAddresses is the relay's own statement about each address it
	// bound (a standby, or the address an L3 move put on it). It can name
	// a sealed standby: never copy it into a pack, a log, or anything that
	// leaves the device.
	BoundAddresses []RelayIdentityBoundAddress `json:"bound_addresses,omitempty"`
	// NetworkdStartedUnix is when systemd-networkd last started on the
	// relay; 0 when not stated.
	NetworkdStartedUnix int64 `json:"networkd_started_unix,omitempty"`
}

// RelayIdentityBoundAddress mirrors identityBoundAddress in
// cmd/daal-relay-mgmt (address_keep.go). Every member is declared: a
// member this struct lacks is dropped on the way in without an error.
type RelayIdentityBoundAddress struct {
	IP string `json:"ip"`
	// OnInterface: the address is on the relay's interface right now.
	OnInterface bool `json:"on_interface"`
	// AcceptsLocally: the relay can connect to itself on the address.
	// Not reachability from outside; that is the publisher's own probe.
	AcceptsLocally bool `json:"accepts_locally"`
	// LostCount / RestoredCount: how often the relay found the address
	// gone, and put it back, since its management program started.
	LostCount        int    `json:"lost_count"`
	RestoredCount    int    `json:"restored_count"`
	LastLostUnix     int64  `json:"last_lost_unix,omitempty"`
	LastRestoredUnix int64  `json:"last_restored_unix,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	// NetworkdKeep: "loaded", "written", or "absent: <why>".
	NetworkdKeep string `json:"networkd_keep"`
}

// Identity calls GET /identity.
//
// The reply is trusted for the same reason every other reply from the
// box is: it arrives on a TLS session pinned to the certificate
// fingerprint recorded when the relay was built (NewClient). That
// matters more here than anywhere else — what comes back is what the
// publisher signs.
func (c *Client) Identity(ctx context.Context, rec *provider.OperatorRecord, privKey ed25519.PrivateKey) (*RelayIdentity, error) {
	req, err := c.signedRequest(ctx, rec, privKey, OpIdentity, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mgmt: identity: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil, fmt.Errorf("%w (status %d)", ErrIdentityUnsupported, resp.StatusCode)
	default:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &StatusError{Op: "identity", Status: resp.StatusCode, Body: strings.TrimSpace(string(raw))}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("mgmt: identity read: %w", err)
	}
	return ParseRelayIdentity(raw)
}

// ParseRelayIdentity decodes and checks an /identity reply — from the
// wire, or from the file a caller saved one to. A document this client
// cannot read exactly is refused: guessing at it would put the guess
// under a signature.
func ParseRelayIdentity(raw []byte) (*RelayIdentity, error) {
	var out RelayIdentity
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("mgmt: identity: not JSON: %w", err)
	}
	if out.IdentityVersion != IdentityVersion {
		return nil, fmt.Errorf("mgmt: identity: version %d is not one this publisher understands (want %d)",
			out.IdentityVersion, IdentityVersion)
	}
	if (out.SSMethod == "") != (out.SSServerKeySHA256 == "") {
		return nil, errors.New("mgmt: identity: shadowsocks method and server-key digest must come together")
	}
	// The site name can become the hello name the wizard signs. One
	// that could never be signed (an address, a bad label) is treated as
	// not stated rather than refusing the identity: nothing else in the
	// reply depends on it.
	if out.SiteName != "" && sni.ValidHelloName(out.SiteName) != nil {
		out.SiteName = ""
	}
	if out.TLSCertNotAfterUnix < 0 {
		out.TLSCertNotAfterUnix = 0
	}
	return &out, nil
}

// Pending reports whether the relay named family as served-but-not-yet-
// identifiable.
func (id *RelayIdentity) Pending(family string) bool {
	if id == nil {
		return false
	}
	for _, f := range id.PendingFamilies {
		if f == family {
			return true
		}
	}
	return false
}

// PortFor returns the port the relay says it serves family on, or 0
// when it does not list the family.
func (id *RelayIdentity) PortFor(family string) int {
	if id == nil {
		return 0
	}
	for _, f := range id.Families {
		if f.Family == family {
			return f.Port
		}
	}
	return 0
}

// IdentityWithFW fetches the relay's identity inside an ephemeral
// firewall window. Read-only on the box.
func IdentityWithFW(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, privKey ed25519.PrivateKey, callerIP string) (*RelayIdentity, error) {
	return withFirewallWindow(ctx, prov, rec, callerIP, func(cli *Client) (*RelayIdentity, error) {
		return cli.Identity(ctx, rec, privKey)
	})
}
