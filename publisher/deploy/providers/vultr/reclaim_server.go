package vultr

import (
	"context"
	"errors"
	"fmt"
	"net"

	"daal/publisher/deploy/provider"
)

// reclaimServer deletes ONE instance the caller named explicitly, with
// IncludeUnclaimedServers set, after re-proving at the moment of the
// delete: the audit verdict is unclaimed (complete instance list), no
// record names this instance id, and a fresh read still passes
// provablyDaal (BOTH ownership tags for a relay whose name equals the
// instance's label, and that label has the derived shape). Then, in the same run: the relay's
// firewall group if it now protects nothing, the relay's one-shot keys if
// no instance of that relay is left, and every reserved IP marked for
// the relay that no record names. Mirrors the Hetzner adapter.
//
// pick is set by account-delete-server: the fresh read must then also
// still be the instance the person saw (label, created time, address).
// nil for account-reclaim.
func (p *Provider) reclaimServer(ctx context.Context, res provider.AuditedResource, claims recordClaims, rep *provider.ReclaimReport, pick *provider.ServerDeletePick) {
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: res.ID, Name: res.Name}
	if res.Verdict != provider.VerdictUnclaimed {
		out.Code = provider.KeptCode(res)
		out.Reason = "refused (" + string(res.Verdict) + "): " + res.Reason
		rep.Add(out)
		return
	}
	if mapHasKey(claims.instanceIDs, res.ID) {
		out.Code = provider.ReclaimKeptClaimed
		out.Reason = "refused: a record you supplied names this instance"
		rep.Add(out)
		return
	}
	inst, err := p.c.InstanceByID(ctx, res.ID)
	switch {
	case errors.Is(err, errInstanceNotFound):
		out.Deleted, out.Code, out.Reason = true, provider.ReclaimAlreadyGone, "already gone"
		rep.Add(out)
		return
	case err != nil:
		out.Code = provider.ReclaimKeptListUnreadable
		out.Reason = fmt.Sprintf("refused: could not re-read the instance before deleting it (%v)", err)
		rep.Add(out)
		return
	}
	if !provablyDaal(inst.Label, inst.Tags) {
		out.Code = provider.ReclaimKeptNotDaal
		out.Reason = "refused: it does not carry Daal's ownership tags matching its own label, so it is not provably Daal's"
		rep.Add(out)
		return
	}
	if pick != nil {
		if why := pick.Mismatch(inst.Label, inst.Created, ipv4String(inst.MainIP)); why != "" {
			out.Code, out.Reason = provider.ReclaimKeptChanged, why
			rep.Add(out)
			return
		}
	}
	if err := p.c.InstanceDelete(ctx, inst.ID); err != nil {
		out.Code = provider.ReclaimDeleteFailed
		out.Reason = fmt.Sprintf("refused: delete failed (%v) — it is still running and still billing", err)
		rep.Add(out)
		return
	}
	out.Deleted, out.Code, out.Reason = true, provider.ReclaimDeleted, "deleted; it is no longer billing"
	rep.Add(out)
	// provablyDaal proved the daal-relay tag equals the label, so the
	// label is the relay the sweep is for.
	relay := inst.Label

	// Is any instance of this relay left?
	relayAlive, listOK := false, true
	if insts, err := p.c.InstanceList(ctx); err != nil {
		listOK = false
		rep.Warnf("could not re-list instances (%v); relay %s's firewall group and keys were left in place", err, relay)
	} else {
		for _, other := range insts {
			if other == nil || other.ID == inst.ID {
				continue
			}
			if r, ok := relayFromTags(other.Tags); ok && r == relay {
				relayAlive = true
			}
			// The instance the relay's record names is its own.
			if rec := claims.relays[relay]; rec != nil && rec.ServerID == other.ID {
				relayAlive = true
			}
		}
	}
	if listOK && !relayAlive {
		desc := firewallGroupDescription(relay)
		if g, err := p.c.FirewallGroupByDescription(ctx, desc); err == nil && g != nil && markedFor(g.Description, relay) {
			o := provider.ReclaimOutcome{Kind: provider.KindFirewall, ID: g.ID, Name: g.Description}
			if g.InstanceCount > 0 {
				o.Code, o.Reason = provider.ReclaimKeptInUse, "refused: it still protects an instance"
			} else if err := p.c.FirewallGroupDelete(ctx, g.ID); err != nil {
				o.Code, o.Reason = provider.ReclaimDeleteFailed, fmt.Sprintf("refused: delete failed (%v)", err)
			} else {
				o.Deleted, o.Code, o.Reason = true, provider.ReclaimDeleted, "deleted"
			}
			rep.Add(o)
		}
		if keys, err := p.c.SSHKeyList(ctx); err == nil {
			for _, k := range keys {
				if !ownsEphemeralKey(k, relay) {
					continue
				}
				o := provider.ReclaimOutcome{Kind: provider.KindSSHKey, ID: k.ID, Name: k.Name}
				if err := p.c.SSHKeyDelete(ctx, k.ID); err != nil {
					o.Code, o.Reason = provider.ReclaimDeleteFailed, fmt.Sprintf("refused: delete failed (%v)", err)
				} else {
					o.Deleted, o.Code, o.Reason = true, provider.ReclaimDeleted, "removed"
				}
				rep.Add(o)
			}
		}
	}

	// Addresses labelled for the relay: only when no instance of it is
	// left. While one is, they are what it is reached on; when the list
	// could not be read, nothing is released on a guess.
	if relayAlive || !listOK {
		rep.Warnf("relay %s may still have an instance, so its reserved IPs were left in place", relay)
		return
	}
	claimIPs := map[string]bool{}
	if pick != nil {
		for _, r := range pick.ClaimIPs {
			claimIPs[r] = true
			if ip := net.ParseIP(r); ip != nil {
				claimIPs[ipv4String(ip)] = true
			}
		}
	}
	rips, err := p.c.ReservedIPList(ctx)
	if err != nil {
		rep.Warnf("could not list reserved IPs (%v); an address reserved for %s may still be billing", err, relay)
		return
	}
	for _, rip := range rips {
		if rip == nil {
			continue
		}
		if r, ok := relayFromMark(rip.Label); !ok || r != relay {
			continue
		}
		o := provider.ReclaimOutcome{Kind: provider.KindFloatingIP, ID: rip.ID, Name: rip.Label}
		switch {
		case mapHasKey(claims.reservedIPs, rip.ID):
			o.Code, o.Reason = provider.ReclaimKeptClaimed, "refused: a record you supplied still names this address"
		case claimIPs[ipv4String(rip.IP)]:
			o.Code, o.Reason = provider.ReclaimKeptClaimed, "refused: this device still holds this address"
		case rip.InstanceID != "" && rip.InstanceID != inst.ID:
			o.Code, o.Reason = provider.ReclaimKeptInUse, fmt.Sprintf("refused: attached to instance %s", rip.InstanceID)
		default:
			if err := p.c.ReservedIPDelete(ctx, rip.ID); err != nil {
				o.Code, o.Reason = provider.ReclaimDeleteFailed, fmt.Sprintf("refused: delete failed (%v) — it is still reserved and still billing", err)
			} else {
				o.Deleted, o.Code, o.Reason = true, provider.ReclaimReleased, "released; it is no longer billing"
			}
		}
		rep.Add(o)
	}
}
