// Package hetzner is the Hetzner Cloud Provider implementation for FRP-4a.
//
// The package wraps the hetznercloud/hcloud-go/v2 SDK behind a narrow
// hcloudClient interface (defined in this file) so tests can run
// against an in-memory fake. The real adapter at adapter.go binds
// the interface to the live SDK.
package hetzner

import (
	"context"
	"daal/publisher/deploy/relayports"
	"net"
	"time"
)

// hcloudClient is the narrow surface the adapter uses against the
// Hetzner Cloud SDK. We define it locally so tests can implement a
// fake without pulling hcloud-go into the test binary.
type hcloudClient interface {
	ServerCreate(ctx context.Context, opts ServerCreateOpts) (*ServerInfo, error)
	ServerRebuild(ctx context.Context, id string, image string, userData string) (*ServerInfo, error)
	ServerByID(ctx context.Context, id string) (*ServerInfo, error)
	ServerByName(ctx context.Context, name string) (*ServerInfo, error)
	ServerList(ctx context.Context) ([]*ServerInfo, error)
	ServerDelete(ctx context.Context, id string) error
	// ServerSetLabels replaces the server's labels with labels (the
	// whole map: Hetzner has no per-key update). The caller reads the
	// current labels and merges first. Used to stamp daal-uses on a
	// server a relay takes over ("use a server I already own").
	ServerSetLabels(ctx context.Context, id string, labels map[string]string) error
	ServerTypePrice(ctx context.Context, region, serverType string) (hourlyEUR, monthlyEUR float64, err error)

	// SSHKeyCreate uploads the public half of the one-shot
	// provisioning keypair. labels are the ownership stamp
	// (managed-by=daal-deploy plus daal-relay=<derived server
	// name>) teardown matches on; see ownsEphemeralKey.
	SSHKeyCreate(ctx context.Context, name string, publicKey []byte, labels map[string]string) (id string, err error)
	SSHKeyDelete(ctx context.Context, id string) error

	// SSHKeyList returns every SSH key on the account with the
	// name + labels teardown needs to prove ownership. Hetzner has
	// no "get by label" for SSH keys, and neither the key id nor
	// its name is persisted on OperatorRecord, so the sweep is
	// list-then-match-by-derived-name.
	SSHKeyList(ctx context.Context) ([]SSHKeyInfo, error)

	// FloatingIPCreate reserves a new floating IP on the account.
	//
	// Until Step 9 no floating-IP CREATION existed anywhere in this
	// repository, which meant the whole L3 rung — the cheapest and
	// fastest answer to the one failure that actually kills a relay,
	// a blocked address — was reachable only by an operator who had
	// reserved an IP by hand in the provider console and knew its
	// numeric id. There was no field to type it into either. A rung
	// nobody can climb is not a rung.
	//
	// opts.HomeLocation is load-bearing, not cosmetic: a floating IP
	// is announced from its home location, and that location is what
	// decides whether the relay's cover SNI is still plausible for
	// the address (see assignFloatingIP's zone check).
	FloatingIPCreate(ctx context.Context, opts FloatingIPCreateOpts) (*FloatingIPInfo, error)

	// FloatingIPDelete releases a floating IP back to the provider.
	// Idempotent: deleting an absent id returns nil.
	//
	// This is the only call in the adapter that STOPS billing for an
	// address, and it is also the only one that can destroy something
	// the operator created themselves. Callers must delete only ids
	// they created (see Provider.ReleaseFloatingIP), because a
	// floating IP the operator reserved by hand is not ours to bin.
	FloatingIPDelete(ctx context.Context, fipID string) error

	// FloatingIPByID reads a floating IP back: its address, its home
	// location, and which server (if any) it is currently attached to.
	//
	// AssignFloatingIP cannot do its job without this. The whole point
	// of an L3 swap is to change the address recipients dial, and the
	// caller supplies an opaque numeric id — so something has to turn
	// that id into an address before the record and the candidate
	// tags can name it. Before Step 9 nothing did, which is exactly
	// why the swap moved nothing.
	FloatingIPByID(ctx context.Context, fipID string) (*FloatingIPInfo, error)

	FloatingIPAssign(ctx context.Context, fipID, serverID string) error
	FloatingIPUnassign(ctx context.Context, fipID string) error

	// FloatingIPList returns every reserved address on the account
	// with the labels and the current attachment.
	//
	// Enumeration, not lookup, and that distinction is the whole
	// reason it exists. Every other floating-IP call here starts
	// from an id somebody already knew. The addresses that cost this
	// project's operator money are precisely the ones nobody knows
	// the id of any more: reserved by an L3 whose record was never
	// written back, or detached by a release that then failed. There
	// is no id to look up, so nothing could ever see them. Account
	// audit (provider.AccountAuditor) is the only caller.
	FloatingIPList(ctx context.Context) ([]*FloatingIPInfo, error)

	// FirewallList returns every firewall on the account with its
	// name and the server ids currently behind it.
	//
	// AppliedToServerIDs is the load-bearing field. A firewall is
	// one relay's only protection for a random mgmt port, so the
	// audit refuses to call one an orphan while anything is still
	// behind it — the same rule FirewallDeleteForServer's SharedWith
	// guard already enforces on the teardown path, applied to a
	// firewall whose server id no longer resolves to anything.
	FirewallList(ctx context.Context) ([]FirewallInfo, error)

	// FirewallDeleteByID deletes one firewall outright.
	// Idempotent: an absent id is success.
	//
	// Separate from FirewallDeleteForServer because that verb keys
	// off a LIVE server id — it derives the name from it and checks
	// what else is attached to it. The orphan case is exactly the
	// one where that server does not exist, so the caller has
	// already had to prove emptiness itself and there is nothing
	// left for the name derivation to key on.
	FirewallDeleteByID(ctx context.Context, firewallID string) error

	// FirewallApplyCloudflareRule creates or updates a firewall
	// rule allowing inbound 443/tcp ONLY from the supplied edge
	// ranges. firewallID is "" on first call (creates a new
	// rule + returns its ID); subsequent calls update the same
	// rule in place and keep every other rule on the firewall.
	//
	// FRP-8: this binds the §11.7 origin firewall to the
	// freshly-fetched Cloudflare edge ranges. Called from the
	// Helper, never from the origin box.
	FirewallApplyCloudflareRule(ctx context.Context, firewallID string, ipv4Ranges, ipv6Ranges []string) (newID string, err error)

	// FirewallAddEphemeralRule appends a single time-bounded
	// inbound rule allowing (callerIP/32, port, tcp) to the
	// server's firewall. Returns a stable rule identifier the
	// caller persists in EphemeralFirewallRule.ID. Hetzner's
	// Cloud Firewalls API does not enforce server-side TTL, so
	// every add and remove also drops the windows already past
	// their expiry (live_client.go sweepExpiredWindows); the
	// Helper is still expected to call FirewallRemoveEphemeralRule
	// on completion. FRP-10 §9.5.2.
	//
	// An error may come WITH a non-empty ruleID: the write may have
	// landed before the failure (read-back failed, concurrent change).
	// Callers remove on any non-empty ruleID, error or not.
	FirewallAddEphemeralRule(ctx context.Context, serverID, callerIP string, port int, expiresAt time.Time) (ruleID string, err error)

	// FirewallRemoveEphemeralRule removes the rule identified by
	// ruleID. Idempotent: removing an absent rule returns nil.
	FirewallRemoveEphemeralRule(ctx context.Context, ruleID string) error

	// FirewallEnsureForServer creates (idempotently) a per-server
	// Hetzner Cloud Firewall with a baseline ruleset that locks
	// the box down so the V2 mgmt-plane port (random, 10000–65535)
	// is reachable only through the wizard's ephemeral allowances
	// added by FirewallAddEphemeralRule.
	//
	// The ruleset opens 80/tcp plus dataPlanePorts from anywhere (so
	// sing-box on the relay can serve recipients) and nothing else.
	// Hetzner's "any inbound rule present → drop everything else by
	// default" semantics make the random mgmt port unreachable until an
	// ephemeral allow rule is added.
	//
	// The firewall is named "daal-relay-<serverID>" so cleanup on
	// teardown is straightforward. Returns the firewall ID; safe
	// to call multiple times for the same server (returns the
	// existing firewall ID without re-attaching).
	//
	// dataPlanePorts is the COMPLETE set of data-plane ports this relay
	// serves, from relayports.FirewallPortsFor(<its families>) — 443
	// included, and only when a family that listens there is served.
	// It is a parameter and not a package constant because the set is
	// not identical on every relay: a family this relay was not asked
	// to serve must not leave its port open, and one it does serve must
	// not be shut. nil means a relay with no declared family set.
	FirewallEnsureForServer(ctx context.Context, serverID string, dataPlanePorts []relayports.Endpoint) (firewallID string, err error)

	// FirewallDeleteForServer detaches and deletes the per-server
	// firewall created by FirewallEnsureForServer. Idempotent:
	// a missing firewall is success (Found=false, Deleted=false).
	//
	// Safety: the firewall is deleted ONLY when nothing but
	// serverID is still attached to it. If the operator (or a
	// second relay) applied it elsewhere, it is left completely
	// alone and the other server ids come back in SharedWith so
	// the caller can tell the user why it survived. Tearing down
	// one relay must never strip another relay's firewall.
	FirewallDeleteForServer(ctx context.Context, serverID string) (FirewallTeardownResult, error)

	// --- the account's server list (account-audit --with-servers) ---
	//
	// Read-only enumeration, used only to show the person every paid
	// thing on the account and what it costs. Nothing deletes on the
	// strength of these answers.

	// PrimaryIPList returns every primary IP on the account. A primary
	// IPv4 assigned to nothing still bills.
	PrimaryIPList(ctx context.Context) ([]PrimaryIPInfo, error)
	// VolumeList returns every volume on the account.
	VolumeList(ctx context.Context) ([]VolumeInfo, error)
	// AccountPricing reads the account's price list (GET /pricing).
	AccountPricing(ctx context.Context) (*AccountPricing, error)
}

// PrimaryIPInfo is one primary IP as the account list sees it.
type PrimaryIPInfo struct {
	ID   string
	Name string
	IP   net.IP
	// Type is "ipv4" or "ipv6".
	Type string
	// AssigneeID is the server it is assigned to, "" when none.
	AssigneeID string
	// AutoDelete: Hetzner deletes it together with its server.
	AutoDelete bool
	Location   string
	Created    time.Time
	Labels     map[string]string
}

// VolumeInfo is one volume as the account list sees it.
type VolumeInfo struct {
	ID     string
	Name   string
	SizeGB int
	// ServerID is the server it is attached to, "" when none.
	ServerID string
	Location string
	Created  time.Time
	Labels   map[string]string
}

// AccountPricing is the part of Hetzner's price list the account list
// needs. Every price is the monthly GROSS amount as Hetzner's decimal
// string, so it can be turned into cents without a float.
type AccountPricing struct {
	Currency string
	// PrimaryIPMonthly maps a primary IP type ("ipv4") and location to
	// its monthly price.
	PrimaryIPMonthly map[string]map[string]string
	// FloatingIPMonthly maps a floating IP type ("ipv4", "ipv6") and
	// home location to its monthly price.
	FloatingIPMonthly map[string]map[string]string
	// BackupPercentage is what backups add, as a percentage of the
	// server price ("20.00").
	BackupPercentage string
	// VolumePerGBMonthly is the monthly price of one GB of volume.
	VolumePerGBMonthly string
}

// FloatingIPCreateOpts is the input to hcloudClient.FloatingIPCreate.
type FloatingIPCreateOpts struct {
	// Name is the provider-side object name. Derived from the relay
	// so an operator reading their Hetzner console can tell which
	// address belongs to which relay.
	Name string
	// HomeLocation is the Hetzner location code the address is
	// announced from ("fsn1", "hel1", …). Required: an address with
	// no home location cannot be checked against the relay's cover
	// SNI, and Hetzner will not create one without it.
	HomeLocation string
	// Description is free text shown in the console.
	Description string
	// Labels are the ownership stamp (managed-by=daal-deploy plus
	// daal-relay=<derived server name>). They are what makes it safe
	// to delete an address later: without them, teardown cannot tell
	// an address daal-deploy reserved from one the operator did.
	Labels map[string]string
}

// FloatingIPInfo is what an hcloudClient returns for a floating IP.
type FloatingIPInfo struct {
	ID string
	// IP is the actual address. This is the field the whole L3 rung
	// turns on — it becomes OperatorRecord.PublicIP and every
	// candidate's public_ip:* tag.
	IP net.IP
	// HomeLocation is where the address is announced from. May differ
	// from the attached server's region: Hetzner allows the
	// cross-location attachment and routes via the home location.
	HomeLocation string
	// ServerID is the server the address is currently attached to,
	// or "" when unattached. Read back after an assign so the adapter
	// proves the routing change landed instead of assuming it.
	ServerID string
	Name     string
	Labels   map[string]string
	// Type is "ipv4" or "ipv6"; the account list prices by it.
	Type string
	// Created is when the address was reserved.
	Created time.Time
}

// SSHKeyInfo is the subset of a Hetzner SSH key teardown needs to
// decide whether the key belongs to a given relay.
type SSHKeyInfo struct {
	ID     string
	Name   string
	Labels map[string]string
}

// FirewallInfo is one firewall as the account audit sees it.
//
// AppliedToServerIDs carries every server currently behind this
// firewall. Empty means nothing is protected by it right now, which is
// half of the orphan proof; the other half is that the server its name
// was derived from no longer exists.
type FirewallInfo struct {
	ID     string
	Name   string
	Labels map[string]string
	// AppliedToServerIDs is servers only. Hetzner firewalls can also
	// be applied by label selector, and such a firewall protects
	// whatever matches the selector at any given moment — including
	// servers that do not exist yet. LabelSelectors being non-empty
	// therefore means "this firewall's blast radius is not a list we
	// can read", and the audit must refuse to call it an orphan.
	AppliedToServerIDs []string
	LabelSelectors     []string
}

// FirewallTeardownResult is what FirewallDeleteForServer did.
//
//	Found   — a firewall named daal-relay-<serverID> exists.
//	Deleted — it is gone now.
//	SharedWith — other server ids still attached; non-empty means
//	             the firewall was deliberately preserved.
type FirewallTeardownResult struct {
	FirewallID string
	Found      bool
	Deleted    bool
	SharedWith []string
}

// Ownership labels stamped on every cloud resource daal-deploy
// creates. labelRelay carries the derived server name
// ("daal-<region>-<hex8 of publisher pubkey>"), which is what makes
// a teardown match proof of ownership rather than a prefix guess.
const (
	labelManagedBy      = "managed-by"
	labelManagedByValue = "daal-deploy"
	labelRelay          = "daal-relay"
)

// ServerCreateOpts is the cloud-provider-agnostic input to
// hcloudClient.ServerCreate. Mirrors the relevant subset of
// hcloud.ServerCreateOpts.
type ServerCreateOpts struct {
	Name       string
	ServerType string
	Region     string
	Image      string
	UserData   string // rendered cloud-init YAML
	SSHKeyIDs  []string
	Labels     map[string]string
}

// ServerInfo is what an hcloudClient returns for a server (created
// or queried). Fields are the subset the adapter needs.
type ServerInfo struct {
	ID         string
	Name       string
	Status     string // "initializing" | "running" | ...
	ServerType string
	Region     string
	PublicIP   net.IP
	PublicIPv6 net.IP
	Labels     map[string]string

	// The fields below feed the account's server list (account-audit
	// --with-servers): what the Servers page shows and prices. Nothing
	// on the provision or teardown paths reads them.

	// Created is when Hetzner created the server. A delete compares it
	// to the second with what the person saw, so a server re-created
	// under the same name is not mistaken for the one on screen.
	Created time.Time
	// Location is the same value as Region. It is kept under its own
	// name because the list reports "location", and Region may one day
	// mean something else on this struct.
	Location string
	// TypeMonthlyGross is the server type's monthly gross price at this
	// location, as a decimal string ("4.5100"), read from the server
	// object itself so a retired type still has a price. "" when the
	// object carries none for this location.
	TypeMonthlyGross string
	// Currency of TypeMonthlyGross. Hetzner bills in euro.
	Currency string
	// BackupsOn: backups are enabled (Hetzner charges a percentage of
	// the server price for them).
	BackupsOn bool
	// PrimaryIPv4ID is the id of the primary IPv4 the server holds, ""
	// when it has none.
	PrimaryIPv4ID string
	// DeleteProtected and RebuildProtected mirror Hetzner's protection
	// flags. A protected server is never offered for deletion.
	DeleteProtected  bool
	RebuildProtected bool
	// VolumeIDs are the volumes attached to the server. VolumeSizesGB
	// is parallel to it; an entry is 0 when the server object did not
	// carry the size (the server answer names volumes by id only), and
	// the account list fills it from the volume list.
	VolumeIDs     []string
	VolumeSizesGB []int
	// FloatingIPIDs are the floating IPs attached to the server.
	FloatingIPIDs []string

	// There is deliberately no root password here. A rebuild answer
	// carries one; it used to be kept for the SSH log viewer, which
	// would send it to whatever answered on port 22 (TW-15ab). The
	// viewer now uses the one-shot key only, so the password is not
	// kept at all.
}
