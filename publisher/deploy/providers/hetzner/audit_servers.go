package hetzner

import (
	"context"
	"math/big"
	"time"

	"daal/publisher/deploy/provider"
)

// THE ACCOUNT'S SERVER LIST (account-audit --with-servers).
//
// The audit above reports only what carries Daal's marks. This adds
// EVERY server on the account and every paid thing attached to nothing,
// with prices, for the app's Servers page. It reads; it never decides
// what may be deleted (account-delete-server decides that again, at
// press time, against a fresh read).
//
// The server rows come from the audit's own ServerList answer, not a
// second read. Two extra lists (primary IPs, volumes) and one price
// list are read; the floating IPs are the audit's own list. About seven
// requests per run.

var _ provider.AccountServerLister = (*Provider)(nil)

// labelUses is written by a rebuild that re-uses a server for another
// relay (G4). The list reports it; a claim matches on it.
const labelUses = "daal-uses"

// AuditAccountWithServers is AuditAccount plus the server list. A
// server list that cannot be read is an error, not a partial answer.
func (p *Provider) AuditAccountWithServers(ctx context.Context, records []*provider.OperatorRecord) (*provider.AccountAudit, error) {
	return p.auditAccount(ctx, records, true)
}

// listServers fills the server-list fields of audit. servers is the
// audit's own ServerList answer; fips and fipErr are its own
// FloatingIPList answer.
func (p *Provider) listServers(ctx context.Context, audit *provider.AccountAudit, servers []*ServerInfo, fips []*FloatingIPInfo, fipErr error, claims recordClaims) {
	audit.ServersListed = true
	audit.Currency = "EUR"
	audit.Servers = []provider.ListedServer{}
	audit.Leftovers = []provider.Leftover{}
	audit.LeftoversComplete = true

	prices, err := p.c.AccountPricing(ctx)
	if err != nil {
		audit.Warnf("could not read Hetzner's price list (%v); server prices are known, the prices of addresses, backups and volumes are not", err)
		prices = nil
	} else {
		audit.PricingComplete = true
	}
	primaries, primErr := p.c.PrimaryIPList(ctx)
	if primErr != nil {
		audit.LeftoversComplete = false
		audit.Warnf("could not list primary IPs (%v); an unassigned primary IPv4 bills and is not shown", primErr)
	}
	volumes, volErr := p.c.VolumeList(ctx)
	if volErr != nil {
		audit.LeftoversComplete = false
		audit.Warnf("could not list volumes (%v); an unattached volume bills and is not shown", volErr)
	}
	if fipErr != nil {
		// The audit already warned about the floating-IP list.
		audit.LeftoversComplete = false
	}

	primaryByID := map[string]PrimaryIPInfo{}
	for _, pip := range primaries {
		primaryByID[pip.ID] = pip
	}
	volumeByID := map[string]VolumeInfo{}
	for _, v := range volumes {
		volumeByID[v.ID] = v
	}
	fipByID := map[string]*FloatingIPInfo{}
	for _, f := range fips {
		if f != nil {
			fipByID[f.ID] = f
		}
	}

	for _, s := range servers {
		if s == nil {
			continue
		}
		audit.Servers = append(audit.Servers, p.listedServer(audit, s, claims, prices, primaryByID, volumeByID, fipByID))
	}

	// --- leftovers: paid, attached to nothing ---
	for _, pip := range primaries {
		// IPv6 primary IPs are free; an assigned one belongs to a server.
		if pip.AssigneeID != "" || pip.Type != "ipv4" {
			continue
		}
		relay, marked := markedRelay(pip.Labels)
		l := provider.Leftover{
			Kind: provider.LeftoverPrimaryIP, ID: pip.ID, Name: pip.Name, Location: pip.Location,
			Address: ipv4String(pip.IP), Created: provider.RFC3339(pip.Created),
			DaalMarked: marked, DaalRelay: relay,
		}
		l.MonthlyCents = primaryIPv4Price(prices, pip.Location)
		l.PriceKnown = l.MonthlyCents != nil
		audit.Leftovers = append(audit.Leftovers, l)
	}
	for _, v := range volumes {
		if v.ServerID != "" {
			continue
		}
		relay, marked := markedRelay(v.Labels)
		l := provider.Leftover{
			Kind: provider.LeftoverVolume, ID: v.ID, Name: v.Name, Location: v.Location,
			SizeGB: v.SizeGB, Created: provider.RFC3339(v.Created),
			DaalMarked: marked, DaalRelay: relay,
		}
		l.MonthlyCents = volumePrice(prices, []int{v.SizeGB})
		l.PriceKnown = l.MonthlyCents != nil
		audit.Leftovers = append(audit.Leftovers, l)
	}
	for _, f := range fips {
		// Labelled or not: an unattached floating IP bills either way.
		if f == nil || f.ServerID != "" {
			continue
		}
		relay, marked := markedRelay(f.Labels)
		l := provider.Leftover{
			Kind: provider.LeftoverFloatingIP, ID: f.ID, Name: f.Name, Location: f.HomeLocation,
			Address: ipv4String(f.IP), Created: provider.RFC3339(f.Created),
			DaalMarked: marked, DaalRelay: relay,
		}
		l.MonthlyCents = floatingIPPrice(prices, f)
		l.PriceKnown = l.MonthlyCents != nil
		verdict, reclaimable := audit.VerdictFor(provider.KindFloatingIP, f.ID)
		l.AuditVerdict, l.Reclaimable = string(verdict), reclaimable
		audit.Leftovers = append(audit.Leftovers, l)
	}
	audit.SortServerList()
}

func (p *Provider) listedServer(audit *provider.AccountAudit, s *ServerInfo, claims recordClaims, prices *AccountPricing,
	primaryByID map[string]PrimaryIPInfo, volumeByID map[string]VolumeInfo, fipByID map[string]*FloatingIPInfo,
) provider.ListedServer {
	relay, marked := markedRelay(s.Labels)
	labels := map[string]string{}
	for k, v := range s.Labels {
		labels[k] = v
	}
	ls := provider.ListedServer{
		ID: s.ID, Name: s.Name, Status: s.Status, ServerType: s.ServerType, Location: s.Location,
		PublicIP: ipv4String(s.PublicIP), Created: provider.RFC3339(s.Created), Labels: labels,
		DaalMarked: marked, DaalUses: s.Labels[labelUses],
		DerivedName: looksLikeDerivedRelayName(s.Name), Provable: provablyDaal(s.Name, s.Labels),
		DeleteProtected: s.DeleteProtected, RebuildProtected: s.RebuildProtected, Backups: s.BackupsOn,
		PrimaryIPv4ID: s.PrimaryIPv4ID,
		FloatingIPIDs: append([]string{}, s.FloatingIPIDs...),
		VolumeIDs:     append([]string{}, s.VolumeIDs...),
	}
	if ls.Location == "" {
		ls.Location = s.Region
	}
	if marked {
		ls.DaalRelay = relay
	}
	if len(s.PublicIPv6) > 0 {
		ls.PublicIPv6 = s.PublicIPv6.String()
	}
	// Whether the primary IPv4 goes with the server is known only when
	// the primary-IP list returned it.
	primaryKnown := s.PrimaryIPv4ID == ""
	if pip, ok := primaryByID[s.PrimaryIPv4ID]; ok {
		ls.PrimaryIPv4AutoDelete = pip.AutoDelete
		primaryKnown = true
		ls.IPv4Kept = addressOlderThanServer(pip.Created, s.Created)
	}
	if !primaryKnown || (s.PrimaryIPv4ID == "" && ls.PublicIP != "") {
		// Unknown counts as kept: an address claim then still holds. A
		// public IPv4 with no primary-IP id says nothing about its age.
		ls.IPv4Kept = true
	}

	// --- price, part by part ---
	parts := &ls.PriceParts
	serverGross, serverOK := provider.Decimal(s.TypeMonthlyGross)
	if serverOK {
		parts.Server = provider.Cents(provider.CentsHalfUp(serverGross))
	}
	switch {
	case s.PrimaryIPv4ID == "":
		parts.PrimaryIPv4 = provider.Cents(0)
	default:
		parts.PrimaryIPv4 = primaryIPv4Price(prices, ls.Location)
	}
	switch {
	case !s.BackupsOn:
		parts.Backups = provider.Cents(0)
	case serverOK && prices != nil:
		if pct, ok := provider.Decimal(prices.BackupPercentage); ok {
			b := new(big.Rat).Mul(serverGross, pct)
			b.Quo(b, big.NewRat(100, 1))
			parts.Backups = provider.Cents(provider.CentsHalfUp(b))
		}
	}
	sizes := make([]int, len(s.VolumeIDs))
	for i, id := range s.VolumeIDs {
		if v, ok := volumeByID[id]; ok {
			sizes[i] = v.SizeGB
		} else if i < len(s.VolumeSizesGB) {
			sizes[i] = s.VolumeSizesGB[i]
		}
	}
	parts.Volumes = volumePrice(prices, sizes)
	// An attached floating IP missing from the list (the list was not
	// read) has no price to look up: the part is unknown.
	var fipCents int64
	fipKnown := true
	for _, id := range s.FloatingIPIDs {
		f := fipByID[id]
		if f == nil {
			fipKnown = false
			continue
		}
		c := floatingIPPrice(prices, f)
		if c == nil {
			fipKnown = false
			continue
		}
		fipCents += *c
	}
	if fipKnown {
		parts.FloatingIPs = provider.Cents(fipCents)
	}
	ls.Finish(ls.PrimaryIPv4AutoDelete, primaryKnown)

	// --- who claims it ---
	ls.Claim = serverClaim(s, &ls, claims)
	verdict, _ := audit.VerdictFor(provider.KindServer, s.ID)
	ls.AuditVerdict = string(verdict)
	return ls
}

// serverClaim is the first supplied record that claims s: by server
// id, then by the effective relay label (daal-uses when set, else the
// daal-relay mark), then by address. ls is s as listed (its marks).
//
// An address claims only for a record that names no server id, unless
// the server may be the record's (ls.AddressMayClaimFor): Hetzner gives
// a deleted server's IPv4 to the next server anyone rents, so a plain
// server at a gone server's old address is not that relay's, and nor
// is a server marked for another relay.
func serverClaim(s *ServerInfo, ls *provider.ListedServer, claims recordClaims) *provider.ServerClaim {
	if i, ok := claims.serverIDIndex[s.ID]; ok {
		return &provider.ServerClaim{By: provider.ClaimByID, RecordIndex: i}
	}
	effective := ls.DaalUses
	if effective == "" {
		effective = ls.DaalRelay
	}
	if effective != "" {
		if i, ok := claims.relayIndex[effective]; ok {
			return &provider.ServerClaim{By: provider.ClaimByRelay, RecordIndex: i}
		}
	}
	if a := ipv4String(s.PublicIP); a != "" {
		if i, ok := provider.AddressClaim(a, ls, claims.addresses, claims.unnamedAddresses, claims.addressRelays); ok {
			return &provider.ServerClaim{By: provider.ClaimByAddress, RecordIndex: i}
		}
	}
	return nil
}

// keptAddressSlack is how much older than its server a primary IPv4
// must be to count as moved there. Hetzner makes a server's own primary
// IPs with the server, seconds apart; one made long before was kept
// from an earlier server, or made on its own, and assigned by a person.
const keptAddressSlack = 10 * time.Minute

// addressOlderThanServer says a primary IPv4 created at ipCreated was
// on the account well before the server created at serverCreated. A
// time Hetzner did not give counts as older: unknown keeps the claim.
func addressOlderThanServer(ipCreated, serverCreated time.Time) bool {
	if ipCreated.IsZero() || serverCreated.IsZero() {
		return true
	}
	return ipCreated.Before(serverCreated.Add(-keptAddressSlack))
}

// primaryIPv4Price is one primary IPv4's monthly price at location;
// nil when the price list was not read or has no entry.
func primaryIPv4Price(prices *AccountPricing, location string) *int64 {
	if prices == nil {
		return nil
	}
	return provider.DecimalCents(prices.PrimaryIPMonthly["ipv4"][location])
}

// floatingIPPrice is one floating IP's monthly price, by its type and
// home location (the same lookup as FloatingIPMonthlyPrice).
func floatingIPPrice(prices *AccountPricing, f *FloatingIPInfo) *int64 {
	if prices == nil || f == nil {
		return nil
	}
	typ := f.Type
	if typ == "" {
		typ = "ipv4"
	}
	return provider.DecimalCents(prices.FloatingIPMonthly[typ][f.HomeLocation])
}

// volumePrice is the monthly price of volumes of these sizes, rounded
// once. 0 for no volumes; nil when a size is unknown (0) or the price
// list was not read.
func volumePrice(prices *AccountPricing, sizesGB []int) *int64 {
	if len(sizesGB) == 0 {
		return provider.Cents(0)
	}
	if prices == nil {
		return nil
	}
	perGB, ok := provider.Decimal(prices.VolumePerGBMonthly)
	if !ok {
		return nil
	}
	total := new(big.Rat)
	for _, gb := range sizesGB {
		if gb <= 0 {
			return nil
		}
		total.Add(total, new(big.Rat).Mul(perGB, big.NewRat(int64(gb), 1)))
	}
	return provider.Cents(provider.CentsHalfUp(total))
}
