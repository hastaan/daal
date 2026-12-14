package hetzner

import (
	"context"
	"errors"
	"fmt"

	"daal/publisher/deploy/provider"
)

// reclaimServer deletes ONE server the caller named explicitly, with
// IncludeUnclaimedServers set, after re-proving at the moment of the
// delete every rule the app states to the person ("Daal only offers to
// delete things it labelled as its own when it made them"):
//
//  1. the fresh audit's verdict is unclaimed (the server list was read
//     completely — ReclaimOrphansWithOpts refuses before this otherwise),
//  2. no record handed in names this server id,
//  3. a fresh read still passes provablyDaal: BOTH ownership labels,
//     managed-by and a daal-relay label equal to the server's own name,
//     and that name has the derived shape daal-<region>-<16 hex>.
//
// A record that claims the RELAY but names another server id does not
// block it: that is the two-servers-for-one-relay case a failed rebuild
// leaves. After the delete, in the same run: the server's daal-relay-<id>
// firewall (only if nothing else is behind it), the relay's one-shot
// keys (only if no server of that relay is left), and every reserved
// address labelled for the relay that no record names (unbind skipped,
// the server is gone).
//
// pick is set by account-delete-server: the fresh read must then also
// still be the server the person saw (name, created time, address) and
// must not be delete-protected. nil for account-reclaim.
func (p *Provider) reclaimServer(ctx context.Context, res provider.AuditedResource, claims recordClaims, rep *provider.ReclaimReport, pick *provider.ServerDeletePick) {
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: res.ID, Name: res.Name}
	if res.Verdict != provider.VerdictUnclaimed {
		out.Code = provider.KeptCode(res)
		out.Reason = "refused (" + string(res.Verdict) + "): " + res.Reason
		rep.Add(out)
		return
	}
	// Defence in depth (PA-24). Today this cannot be reached: a server a
	// supplied record names never gets the unclaimed verdict above, so
	// removing this check fails no test. It stays on purpose, because a
	// delete here cannot be undone and a later change to the audit must
	// not be the only thing between a claimed server and its deletion.
	// Do not read the missing test as coverage.
	if _, claimed := claims.serverIDs[res.ID]; claimed {
		out.Code = provider.ReclaimKeptClaimed
		out.Reason = "refused: a record you supplied names this server"
		rep.Add(out)
		return
	}
	srv, err := p.c.ServerByID(ctx, res.ID)
	switch {
	case errors.Is(err, errServerNotFound):
		out.Deleted, out.Code, out.Reason = true, provider.ReclaimAlreadyGone, "already gone"
		rep.Add(out)
		return
	case err != nil:
		out.Code = provider.ReclaimKeptListUnreadable
		out.Reason = fmt.Sprintf("refused: could not re-read the server before deleting it (%v)", err)
		rep.Add(out)
		return
	}
	if !provablyDaal(srv.Name, srv.Labels) {
		out.Code = provider.ReclaimKeptNotDaal
		out.Reason = "refused: it does not carry Daal's ownership labels matching its own name, so it is not provably Daal's"
		rep.Add(out)
		return
	}
	if pick != nil {
		if why := pick.Mismatch(srv.Name, srv.Created, ipv4String(srv.PublicIP)); why != "" {
			out.Code, out.Reason = provider.ReclaimKeptChanged, why
			rep.Add(out)
			return
		}
		if srv.DeleteProtected {
			out.Code, out.Reason = provider.ReclaimKeptProtected, "refused: delete protection is on for this server"
			rep.Add(out)
			return
		}
	}
	if err := p.c.ServerDelete(ctx, srv.ID); err != nil {
		out.Code = provider.ReclaimDeleteFailed
		out.Reason = fmt.Sprintf("refused: delete failed (%v) — it is still running and still billing", err)
		rep.Add(out)
		return
	}
	out.Deleted, out.Code, out.Reason = true, provider.ReclaimDeleted, "deleted; it is no longer billing"
	rep.Add(out)
	// provablyDaal proved the daal-relay label equals the name, so the
	// name is the relay the sweep is for.
	p.sweepAfterServerReclaim(ctx, srv.ID, srv.Name, claims, rep, pick)
}

func (p *Provider) sweepAfterServerReclaim(ctx context.Context, serverID, relay string, claims recordClaims, rep *provider.ReclaimReport, pick *provider.ServerDeletePick) {
	// The firewall named for that server, only when no other server sits
	// behind it.
	p.sweepServerFirewall(ctx, serverID, rep)

	// One-shot keys: only when no server of that relay is left.
	other, otherErr := p.c.ServerByName(ctx, relay)
	// The relay still runs on another server (the deleted one was its
	// second): its labelled addresses are what that server is reached
	// on, so none is given back.
	relayAlive := otherErr == nil && other != nil && other.ID != serverID && other.Status != statusDeleting
	aliveID := ""
	if relayAlive {
		aliveID = other.ID
	}
	// The record that claims the relay names its own server (Hetzner
	// names are unique, so a relay's second server and its recorded one
	// differ in name): while that one is on the account, the relay runs.
	if rec := claims.relays[relay]; !relayAlive && rec != nil && rec.ServerID != "" && rec.ServerID != serverID {
		own, err := p.c.ServerByID(ctx, rec.ServerID)
		switch {
		case err == nil && own != nil:
			relayAlive, aliveID = true, own.ID
		case err != nil && !errors.Is(err, errServerNotFound):
			rep.Warnf("could not confirm relay %s has no other server (%v); its addresses were left in place", relay, err)
			return
		}
	}
	if otherErr == nil && other != nil {
		rep.Warnf("relay %s still has server %s, so its one-shot keys were left in place", relay, other.ID)
	} else if otherErr != nil && !errors.Is(otherErr, errServerNotFound) {
		rep.Warnf("could not confirm relay %s has no other server (%v); its one-shot keys were left in place", relay, otherErr)
	} else if keys, err := p.c.SSHKeyList(ctx); err != nil {
		rep.Warnf("could not list SSH keys (%v); relay %s's one-shot keys were left in place", err, relay)
	} else {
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

	// Reserved addresses labelled for this relay that no record names,
	// only when no server of the relay is left (or none could be
	// confirmed: nothing is released on a guess).
	if relayAlive {
		rep.Warnf("relay %s still has server %s, so its addresses were left in place", relay, aliveID)
		return
	}
	if otherErr != nil && !errors.Is(otherErr, errServerNotFound) {
		rep.Warnf("could not confirm relay %s has no other server; its addresses were left in place", relay)
		return
	}
	var claimIPs map[string]bool
	if pick != nil {
		claimIPs = claimIPSet(pick.ClaimIPs)
	}
	fips, err := p.c.FloatingIPList(ctx)
	if err != nil {
		rep.Warnf("could not list floating IPs (%v); an address reserved for %s may still be billing", err, relay)
		return
	}
	for _, f := range fips {
		if f == nil {
			continue
		}
		if r, ok := markedRelay(f.Labels); !ok || r != relay {
			continue
		}
		o := provider.ReclaimOutcome{Kind: provider.KindFloatingIP, ID: f.ID, Name: f.Name}
		switch {
		case hasKey(claims.floatingIPs, f.ID):
			o.Code, o.Reason = provider.ReclaimKeptClaimed, "refused: a record you supplied still names this address"
		case claimIPs[ipv4String(f.IP)]:
			o.Code, o.Reason = provider.ReclaimKeptClaimed, "refused: this device still holds this address"
		case f.ServerID != "" && f.ServerID != serverID:
			o.Code, o.Reason = provider.ReclaimKeptInUse, fmt.Sprintf("refused: attached to server %s", f.ServerID)
		default:
			if err := p.c.FloatingIPDelete(ctx, f.ID); err != nil {
				o.Code, o.Reason = provider.ReclaimDeleteFailed, fmt.Sprintf("refused: delete failed (%v) — it is still reserved and still billing", err)
			} else {
				o.Deleted, o.Code, o.Reason = true, provider.ReclaimReleased, "released; it is no longer billing"
			}
		}
		rep.Add(o)
	}
}

func hasKey(m map[string]string, k string) bool {
	_, ok := m[k]
	return ok
}

// sweepServerFirewall deletes the daal-relay-<serverID> firewall a
// deleted server leaves, through FirewallDeleteForServer, which keeps a
// firewall any other server still sits behind. No outcome when there
// was no such firewall.
func (p *Provider) sweepServerFirewall(ctx context.Context, serverID string, rep *provider.ReclaimReport) {
	fw, err := p.c.FirewallDeleteForServer(ctx, serverID)
	if err != nil {
		rep.Add(provider.ReclaimOutcome{Kind: provider.KindFirewall, Name: firewallNameForServer(serverID),
			Code: provider.ReclaimDeleteFailed, Reason: fmt.Sprintf("refused: delete failed (%v)", err)})
		return
	}
	if !fw.Found {
		return
	}
	o := provider.ReclaimOutcome{Kind: provider.KindFirewall, ID: fw.FirewallID, Name: firewallNameForServer(serverID)}
	if len(fw.SharedWith) > 0 {
		o.Code, o.Reason = provider.ReclaimKeptInUse, "refused: still applied to another server"
	} else {
		o.Deleted, o.Code, o.Reason = true, provider.ReclaimDeleted, "deleted; nothing was behind it"
	}
	rep.Add(o)
}
