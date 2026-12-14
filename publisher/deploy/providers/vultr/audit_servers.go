package vultr

import (
	"context"
	"strings"

	"daal/publisher/deploy/provider"
)

// THE ACCOUNT'S SERVER LIST (account-audit --with-servers), Vultr half.
//
// Same contract as the Hetzner half: every instance on the account and
// every paid thing attached to nothing, with prices, read from the
// audit's own instance list. It reads; it never decides what may be
// deleted.
//
// What Vultr does not tell us is reported as unknown, never as zero:
// backups (billed on top of the plan) and reserved IPs have no price in
// the API this adapter reads. Blocks carry their own monthly `cost`.
// Extra requests: /plans and /blocks; reserved IPs are the audit's own
// list. About six requests per run.

var _ provider.AccountServerLister = (*Provider)(nil)

// AuditAccountWithServers is AuditAccount plus the server list. An
// instance list that cannot be read is an error, not a partial answer.
func (p *Provider) AuditAccountWithServers(ctx context.Context, records []*provider.OperatorRecord) (*provider.AccountAudit, error) {
	return p.auditAccount(ctx, records, true)
}

func (p *Provider) listServers(ctx context.Context, audit *provider.AccountAudit, instances []*InstanceInfo, rips []*ReservedIPInfo, ripErr error, claims recordClaims) {
	audit.ServersListed = true
	audit.Currency = "USD"
	audit.Servers = []provider.ListedServer{}
	audit.Leftovers = []provider.Leftover{}
	audit.LeftoversComplete = ripErr == nil

	plans, err := p.c.PlanList(ctx)
	if err != nil {
		audit.Warnf("could not read Vultr's plan list (%v); server prices are not known", err)
		plans = nil
	} else {
		audit.PricingComplete = true
	}
	blocks, blockErr := p.c.BlockList(ctx)
	if blockErr != nil {
		audit.LeftoversComplete = false
		audit.Warnf("could not list block storage (%v); an unattached volume bills and is not shown", blockErr)
	}

	for _, inst := range instances {
		if inst == nil {
			continue
		}
		audit.Servers = append(audit.Servers, listedInstance(audit, inst, claims, plans, blocks, blockErr == nil, rips, ripErr == nil))
	}

	for _, rip := range rips {
		// Labelled or not: a detached reserved IP bills either way.
		if rip == nil || rip.InstanceID != "" {
			continue
		}
		relay, marked := relayFromMark(rip.Label)
		l := provider.Leftover{
			Kind: provider.LeftoverReservedIP, ID: rip.ID, Name: rip.Label, Location: rip.Region,
			Address: ipv4String(rip.IP), DaalMarked: marked, DaalRelay: relay,
			// Vultr's API gives no reserved-IP price: unknown.
		}
		verdict, reclaimable := audit.VerdictFor(provider.KindFloatingIP, rip.ID)
		l.AuditVerdict, l.Reclaimable = string(verdict), reclaimable
		audit.Leftovers = append(audit.Leftovers, l)
	}
	for _, b := range blocks {
		if b.InstanceID != "" {
			continue
		}
		relay, marked := relayFromMark(b.Label)
		l := provider.Leftover{
			Kind: provider.LeftoverBlock, ID: b.ID, Name: b.Label, Location: b.Region,
			SizeGB: b.SizeGB, Created: provider.RFC3339(b.Created),
			DaalMarked: marked, DaalRelay: relay,
		}
		l.MonthlyCents = provider.DecimalCents(b.MonthlyCost)
		l.PriceKnown = l.MonthlyCents != nil
		audit.Leftovers = append(audit.Leftovers, l)
	}
	audit.SortServerList()
}

func listedInstance(audit *provider.AccountAudit, inst *InstanceInfo, claims recordClaims, plans map[string]PlanInfo,
	blocks []BlockInfo, blocksRead bool, rips []*ReservedIPInfo, ripsRead bool,
) provider.ListedServer {
	relay, marked := relayFromTags(inst.Tags)
	ls := provider.ListedServer{
		ID: inst.ID, Name: inst.Label, Status: inst.Status, ServerType: inst.Plan, Location: inst.Region,
		PublicIP: ipv4String(inst.MainIP), Created: provider.RFC3339(inst.Created), Labels: tagsAsLabels(inst.Tags),
		DaalMarked: marked, DerivedName: looksLikeDerivedRelayLabel(inst.Label),
		Provable: provablyDaal(inst.Label, inst.Tags), Backups: inst.BackupsOn,
		FloatingIPIDs: []string{}, VolumeIDs: []string{},
	}
	if marked {
		ls.DaalRelay = relay
	}
	if len(inst.V6Main) > 0 {
		ls.PublicIPv6 = inst.V6Main.String()
	}

	parts := &ls.PriceParts
	if plans != nil {
		if plan, ok := plans[inst.Plan]; ok {
			parts.Server = provider.DecimalCents(plan.MonthlyCost)
		}
	}
	// Vultr has no primary IPs to bill separately.
	parts.PrimaryIPv4 = provider.Cents(0)
	if !inst.BackupsOn {
		parts.Backups = provider.Cents(0)
	} // on: Vultr's API does not say what they cost, so unknown
	if blocksRead {
		var sum int64
		known := true
		for _, b := range blocks {
			if b.InstanceID != inst.ID {
				continue
			}
			ls.VolumeIDs = append(ls.VolumeIDs, b.ID)
			if c := provider.DecimalCents(b.MonthlyCost); c != nil {
				sum += *c
			} else {
				known = false
			}
		}
		if known {
			parts.Volumes = provider.Cents(sum)
		}
	}
	// A main IP that is a reserved IP was kept on the account apart
	// from the instance; with the list unread, whether it is is unknown,
	// which counts as kept (an address claim then still holds).
	ls.IPv4Kept = !ripsRead
	if ripsRead {
		for _, rip := range rips {
			if rip == nil {
				continue
			}
			if a := ipv4String(rip.IP); a != "" && a == ls.PublicIP {
				ls.IPv4Kept = true
			}
			if rip.InstanceID == inst.ID {
				ls.FloatingIPIDs = append(ls.FloatingIPIDs, rip.ID)
			}
		}
		if len(ls.FloatingIPIDs) == 0 {
			parts.FloatingIPs = provider.Cents(0)
		} // attached reserved IPs: no price in the API, unknown
	}
	ls.Finish(false, true)

	ls.Claim = instanceClaim(inst, &ls, claims)
	verdict, _ := audit.VerdictFor(provider.KindServer, inst.ID)
	ls.AuditVerdict = string(verdict)
	return ls
}

// instanceClaim is the first supplied record that claims inst: by
// instance id, then by its relay tag, then by address. ls is inst as
// listed (its marks).
//
// An address claims only for a record that names no instance id,
// unless the instance may be the record's (ls.AddressMayClaimFor):
// Vultr gives a destroyed instance's IPv4 to the next one anyone
// deploys, and an instance marked for another relay is that relay's.
func instanceClaim(inst *InstanceInfo, ls *provider.ListedServer, claims recordClaims) *provider.ServerClaim {
	if i, ok := claims.instanceIDIndex[inst.ID]; ok {
		return &provider.ServerClaim{By: provider.ClaimByID, RecordIndex: i}
	}
	if ls.DaalRelay != "" {
		if i, ok := claims.relayIndex[ls.DaalRelay]; ok {
			return &provider.ServerClaim{By: provider.ClaimByRelay, RecordIndex: i}
		}
	}
	if a := ipv4String(inst.MainIP); a != "" {
		if i, ok := provider.AddressClaim(a, ls, claims.addresses, claims.unnamedAddresses, claims.addressRelays); ok {
			return &provider.ServerClaim{By: provider.ClaimByAddress, RecordIndex: i}
		}
	}
	return nil
}

// tagsAsLabels shows Vultr's tags in the list's labels map: each tag
// split at its first ':' ("managed-by:daal-deploy" -> managed-by =
// daal-deploy); a tag without one is a key with an empty value.
func tagsAsLabels(tags []string) map[string]string {
	out := map[string]string{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		k, v, _ := strings.Cut(t, ":")
		out[k] = v
	}
	return out
}
