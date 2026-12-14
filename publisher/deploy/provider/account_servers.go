package provider

import (
	"encoding/json"
	"math/big"
	"net"
	"sort"
	"strconv"
	"time"
)

// THE ACCOUNT'S SERVER LIST — what account-audit --with-servers adds.
//
// The audit (audit.go) reports only what carries Daal's ownership
// marks, because its job is deciding what may be reclaimed. The app's
// Servers page needs more: EVERY server on the hosting account, Daal's
// or not, with what it costs, plus the paid things attached to nothing
// (leftovers). These are facts, not decisions. Which server is "on this
// phone" is decided by the app from its own records (S2); what may be
// deleted is decided again, at press time, by account-delete-server.
//
// Money is integer cents in the account's currency, parsed from the
// provider's decimal strings and rounded half up. It never passes
// through a float. A price this tool could not read is null on the
// wire — unknown, never zero. Totals are not computed here.

// ServerClaim is which supplied record claims a server, and how.
type ServerClaim struct {
	// By is "id" (a record's server_id is this server), "relay" (the
	// server's effective relay label is a record's derived name) or
	// "address" (a record's public_ip or server_ipv4 is this server's
	// IPv4). The first that matches wins, in that order.
	//
	// An address is not proof on its own: a hosting company hands a
	// deleted server's IPv4 to the next server anyone rents. So an
	// address claims a server only when the record names no server id
	// of its own (an older record, a setup that never wrote one), or
	// when the server could be the record's (AddressMayClaimFor): it
	// carries a Daal mark that names no other relay, or its IPv4 was on
	// the account before it.
	// A record that names another server and an unmarked server at its
	// old address is a recycled address, not a claim (2026-12-14).
	By string `json:"by"`
	// RecordIndex is the 0-based position of the claiming record in
	// --record-file order.
	RecordIndex int `json:"record_index"`
}

// Claim kinds.
const (
	ClaimByID      = "id"
	ClaimByRelay   = "relay"
	ClaimByAddress = "address"
)

// PriceParts is a server's monthly price, by part, in cents. A nil
// part is unknown; a zero part is known to cost nothing (nothing of
// that kind is attached, or backups are off).
type PriceParts struct {
	Server      *int64 `json:"server"`
	PrimaryIPv4 *int64 `json:"primary_ipv4"`
	Backups     *int64 `json:"backups"`
	Volumes     *int64 `json:"volumes"`
	FloatingIPs *int64 `json:"floating_ips"`
}

// ListedServer is one server on the account.
type ListedServer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	ServerType string `json:"server_type"`
	Location   string `json:"location"`
	PublicIP   string `json:"public_ip"`
	PublicIPv6 string `json:"public_ipv6"`
	// Created is RFC3339 in UTC, to the second; "" when the provider
	// gave no time that parsed.
	Created string `json:"created"`
	// Labels are the provider's labels (Vultr: the tags, split at the
	// first ':'). Never null.
	Labels map[string]string `json:"labels"`

	// DaalMarked: both ownership marks are present (managed-by and the
	// per-relay one). DaalRelay is the per-relay mark's value, only
	// when DaalMarked. DaalUses is the daal-uses label (Hetzner), "".
	DaalMarked bool   `json:"daal_marked"`
	DaalRelay  string `json:"daal_relay"`
	DaalUses   string `json:"daal_uses"`
	// DerivedName: the name has the shape Daal mints for a relay.
	DerivedName bool `json:"derived_name"`
	// Provable: the adapter's provablyDaal rule holds.
	Provable bool `json:"provable"`
	// IPv4Kept: the server's IPv4 was on the account before the server
	// (Hetzner: its primary IPv4 is well older than the server, so a
	// person moved it there; Vultr: it is a reserved IP), or whether it
	// was could not be read. Such an address may still be a relay's.
	IPv4Kept bool `json:"ipv4_kept"`

	DeleteProtected  bool `json:"delete_protected"`
	RebuildProtected bool `json:"rebuild_protected"`
	Backups          bool `json:"backups"`

	// PrimaryIPv4ID is the server's primary IPv4 (Hetzner), "" when
	// none. PrimaryIPv4AutoDelete: Hetzner deletes it with the server.
	PrimaryIPv4ID         string `json:"primary_ipv4_id"`
	PrimaryIPv4AutoDelete bool   `json:"primary_ipv4_auto_delete"`
	// FloatingIPIDs and VolumeIDs are attached to this server. Never
	// null.
	FloatingIPIDs []string `json:"floating_ip_ids"`
	VolumeIDs     []string `json:"volume_ids"`

	// MonthlyCents is the sum of the known PriceParts; nil only when
	// the server part itself is unknown. PriceKnown is false when any
	// part is unknown.
	MonthlyCents *int64     `json:"monthly_cents"`
	PriceKnown   bool       `json:"price_known"`
	PriceParts   PriceParts `json:"price_parts"`
	// SavesCents is what deleting ONLY this server stops billing:
	// server + backups + the primary IPv4 when it is deleted with the
	// server. Attached volumes and floating IPs keep billing. nil when
	// any part it includes is unknown (the server, its backups, the
	// primary IPv4 that goes with it, or whether that IPv4 goes with
	// it): a saving is never stated short.
	SavesCents *int64 `json:"saves_cents"`

	// Claim is the supplied record that claims this server, nil when
	// none does.
	Claim *ServerClaim `json:"claim"`
	// AuditVerdict is this server's verdict in Resources when the audit
	// lists it, else "".
	AuditVerdict string `json:"audit_verdict"`
}

// AddressMayClaimFor says whether a record that names ANOTHER server
// may still claim this one by address. relay is that record's derived
// relay name ("" when the record has none to derive).
//
// Its IPv4 was kept on the account from before it (IPv4Kept), or it
// carries a Daal mark (both ownership labels, a daal-uses label, or a
// Daal-derived name) that does not name another relay: when relay is
// known, the effective relay label (daal-uses, else the daal-relay
// mark) must be relay, or with no label the derived name must be. A server marked for another
// relay is that relay's (built from another device on the same
// account), even at this record's old address. Otherwise the address is
// one the hosting company recycled and says nothing about whose the
// server is. A record that names no server id claims by address
// always. The app's classify (servers.rs, address_may_claim_for)
// applies the same rule.
func (s *ListedServer) AddressMayClaimFor(relay string) bool {
	if s.IPv4Kept {
		return true
	}
	if !s.DaalMarked && s.DaalUses == "" && !s.DerivedName {
		return false
	}
	if relay == "" {
		return true
	}
	named := s.DaalUses
	if named == "" {
		named = s.DaalRelay
	}
	if named != "" {
		return named == relay
	}
	if s.DerivedName {
		return s.Name == relay
	}
	return true
}

// AddressClaim is the record index that claims ls at address a: the
// first record at a (addresses, its derived relay in addressRelays)
// when ls.AddressMayClaimFor that relay, else the first record at a
// that names no server id (unnamed). Both adapters use it.
func AddressClaim(a string, ls *ListedServer, addresses, unnamed map[string]int, addressRelays map[string]string) (int, bool) {
	if i, ok := addresses[a]; ok && ls.AddressMayClaimFor(addressRelays[a]) {
		return i, true
	}
	i, ok := unnamed[a]
	return i, ok
}

// Leftover kinds.
const (
	LeftoverPrimaryIP  = "primary-ip"
	LeftoverVolume     = "volume"
	LeftoverFloatingIP = "floating-ip"
	LeftoverReservedIP = "reserved-ip"
	LeftoverBlock      = "block"
)

// Leftover is one paid thing on the account that no server uses.
type Leftover struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
	Address  string `json:"address"`
	SizeGB   int    `json:"size_gb"`
	Created  string `json:"created"`

	DaalMarked bool   `json:"daal_marked"`
	DaalRelay  string `json:"daal_relay"`

	MonthlyCents *int64 `json:"monthly_cents"`
	PriceKnown   bool   `json:"price_known"`

	// AuditVerdict and Reclaimable are copied from the audit resource
	// with the same kind and id (floating IPs only); "" and false
	// otherwise. Reclaimable here is the audit's word, not an offer:
	// leftovers are removed in the hosting console in v1, except the
	// Daal-proven orphans account-reclaim already handles.
	AuditVerdict string `json:"audit_verdict"`
	Reclaimable  bool   `json:"reclaimable"`
}

// MarshalJSON keeps the server-list fields off the wire unless the
// list was made, and makes them [] rather than absent or null when it
// was. An old reader sees exactly the audit it always saw.
func (a AccountAudit) MarshalJSON() ([]byte, error) {
	type plain AccountAudit // same fields, no MarshalJSON
	if !a.ServersListed {
		p := plain(a)
		p.Servers, p.Leftovers = nil, nil
		return json.Marshal(p)
	}
	// A copy, so encoding never writes into the caller's slice.
	servers := append([]ListedServer{}, a.Servers...)
	leftovers := a.Leftovers
	if leftovers == nil {
		leftovers = []Leftover{}
	}
	for i := range servers {
		servers[i].normalise()
	}
	// The outer fields shadow the embedded omitempty ones (encoding/json
	// prefers the shallower field), so an empty list is written as [].
	return json.Marshal(struct {
		plain
		Servers   []ListedServer `json:"servers"`
		Leftovers []Leftover     `json:"leftovers"`
	}{plain(a), servers, leftovers})
}

// normalise makes the never-null fields non-nil.
func (s *ListedServer) normalise() {
	if s.Labels == nil {
		s.Labels = map[string]string{}
	}
	if s.FloatingIPIDs == nil {
		s.FloatingIPIDs = []string{}
	}
	if s.VolumeIDs == nil {
		s.VolumeIDs = []string{}
	}
}

// SortServerList puts Servers and Leftovers in a stable order, so two
// runs against an unchanged account give identical output. Numeric
// ids sort as numbers.
func (a *AccountAudit) SortServerList() {
	sort.SliceStable(a.Servers, func(i, j int) bool { return idLess(a.Servers[i].ID, a.Servers[j].ID) })
	sort.SliceStable(a.Leftovers, func(i, j int) bool {
		if a.Leftovers[i].Kind != a.Leftovers[j].Kind {
			return a.Leftovers[i].Kind < a.Leftovers[j].Kind
		}
		return idLess(a.Leftovers[i].ID, a.Leftovers[j].ID)
	})
}

func idLess(a, b string) bool {
	na, ea := strconv.ParseUint(a, 10, 64)
	nb, eb := strconv.ParseUint(b, 10, 64)
	if ea == nil && eb == nil {
		return na < nb
	}
	return a < b
}

// VerdictFor returns the audit verdict of the resource of this kind
// and id, and whether it is reclaimable; ("", false) when the audit
// does not list it.
func (a *AccountAudit) VerdictFor(kind, id string) (AuditVerdict, bool) {
	for _, r := range a.Resources {
		if r.Kind == kind && r.ID == id {
			return r.Verdict, r.Reclaimable
		}
	}
	return "", false
}

// --- money ---------------------------------------------------------

// Decimal parses a provider's decimal price string ("4.5100") exactly.
// false for "" or anything that is not a non-negative decimal.
func Decimal(s string) (*big.Rat, bool) {
	if s == "" {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, false
	}
	return r, true
}

// CentsHalfUp turns an amount in currency units into whole cents,
// rounding half up (0.005 -> 1 cent). x must be non-negative.
func CentsHalfUp(x *big.Rat) int64 {
	c := new(big.Rat).Mul(x, big.NewRat(100, 1))
	c.Add(c, big.NewRat(1, 2))
	q := new(big.Int).Quo(c.Num(), c.Denom()) // floor for non-negative
	return q.Int64()
}

// DecimalCents is Decimal then CentsHalfUp; nil when s does not parse.
func DecimalCents(s string) *int64 {
	r, ok := Decimal(s)
	if !ok {
		return nil
	}
	c := CentsHalfUp(r)
	return &c
}

// Cents returns a pointer to v, for a known price part.
func Cents(v int64) *int64 { return &v }

// Finish fills MonthlyCents, PriceKnown and SavesCents from PriceParts.
// savesPrimary says whether the primary IPv4 goes with the server;
// primaryKnown is false when that could not be read (a primary IPv4 the
// primary-IP list did not return).
func (s *ListedServer) Finish(savesPrimary, primaryKnown bool) {
	p := s.PriceParts
	parts := []*int64{p.Server, p.PrimaryIPv4, p.Backups, p.Volumes, p.FloatingIPs}
	s.PriceKnown = true
	var sum int64
	for _, v := range parts {
		if v == nil {
			s.PriceKnown = false
			continue
		}
		sum += *v
	}
	if p.Server == nil {
		s.MonthlyCents, s.SavesCents = nil, nil
		return
	}
	s.MonthlyCents = Cents(sum)
	if p.Backups == nil || !primaryKnown || (savesPrimary && p.PrimaryIPv4 == nil) {
		s.SavesCents = nil
		return
	}
	saves := *p.Server + *p.Backups
	if savesPrimary {
		saves += *p.PrimaryIPv4
	}
	s.SavesCents = Cents(saves)
}

// ListedIDs is the set of server ids in one read of the account.
func ListedIDs(servers []ListedServer) map[string]bool {
	out := make(map[string]bool, len(servers))
	for _, s := range servers {
		out[s.ID] = true
	}
	return out
}

// RFC3339 renders t as the wire's created string; "" for a zero time.
func RFC3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// SpareOfItsRelay says whether a relay-label claim is only that: the
// server carries the claiming record's relay name, but the record names
// ANOTHER server, and no supplied record names this one by id or by
// address. That is the relay's second server (a server replaced at the
// hosting company's website, a duplicate a killed run left): the
// Servers page lists it as "Second server for <relay>" and may delete
// it, as the account check did before it. A relay claim on a server
// its record does not name yet (an empty server_id: a setup that has
// not saved its server) is never spare.
//
// Nor is one whose record names a server that is no longer on the
// account (listedIDs, the ids of the same complete read): then this
// server is most likely the relay's ONLY server, built again by another
// device or replaced at the hosting company (the PA-3 shape), and
// deleting it would take the relay down.
//
// serverIPv4 is the server's IPv4 as text ("" when it has none).
func SpareOfItsRelay(claim *ServerClaim, serverID, serverIPv4 string, records []*OperatorRecord, listedIDs map[string]bool) bool {
	if claim == nil || claim.By != ClaimByRelay || claim.RecordIndex < 0 || claim.RecordIndex >= len(records) {
		return false
	}
	owner := records[claim.RecordIndex]
	if owner == nil || owner.ServerID == "" || owner.ServerID == serverID {
		return false
	}
	if !listedIDs[owner.ServerID] {
		return false
	}
	for _, rec := range records {
		if rec == nil {
			continue
		}
		if rec.ServerID == serverID {
			return false
		}
		for _, ip := range []net.IP{rec.PublicIP, rec.ServerIPv4} {
			if serverIPv4 != "" && ip != nil && ip.String() == serverIPv4 {
				return false
			}
		}
	}
	return true
}
