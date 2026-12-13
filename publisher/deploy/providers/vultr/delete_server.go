package vultr

import (
	"context"
	"errors"
	"fmt"
	"net"

	"daal/publisher/deploy/provider"
)

// account-delete-server, Vultr half. The same steps as the Hetzner half
// (providers/hetzner/delete_server.go), against a fresh read of the
// whole account:
//
//  1. the instance list cannot be read          -> kept_list_unreadable
//  2. the id is gone                            -> already_gone
//  3. label / created second / IPv4 differ      -> kept_changed
//  4. anything the caller holds claims it       -> kept_claimed
//  5. (Vultr has no delete protection)
//  6. provably Daal's: reclaim's instance delete and its sweep
//  7. otherwise: re-read and delete the instance alone. No firewall
//     sweep: a Vultr firewall group is per relay, not per instance, and
//     is left for account-reclaim. No key, no address.
//
// Attached reserved IPs are known only from the reserved-IP list, so a
// list that could not be read is a refusal: one of them might be
// claimed.

var _ provider.AccountServerDeleter = (*Provider)(nil)

// DeleteAccountServer implements provider.AccountServerDeleter.
func (p *Provider) DeleteAccountServer(ctx context.Context, records []*provider.OperatorRecord, pick provider.ServerDeletePick) (*provider.ReclaimReport, error) {
	rep := provider.NewReclaimReport("vultr")
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName}
	keep := func(code, reason string) (*provider.ReclaimReport, error) {
		out.Code, out.Reason = code, reason
		rep.Add(out)
		return rep, nil
	}

	// 1.
	audit, snap, err := p.auditAccountSnap(ctx, records, true)
	if err != nil {
		return keep(provider.ReclaimKeptListUnreadable,
			fmt.Sprintf("refused: the account's instance list could not be read (%v); nothing was deleted", err))
	}
	if !audit.ServerListComplete {
		return keep(provider.ReclaimKeptListUnreadable, "refused: the account's instance list could not be read; nothing was deleted")
	}

	// 2.
	var ls *provider.ListedServer
	for i := range audit.Servers {
		if audit.Servers[i].ID == pick.ID {
			ls = &audit.Servers[i]
			break
		}
	}
	var inst *InstanceInfo
	for _, in := range snap.instances {
		if in != nil && in.ID == pick.ID {
			inst = in
			break
		}
	}
	if ls == nil || inst == nil {
		out.Deleted = true
		return keep(provider.ReclaimAlreadyGone, "already gone")
	}
	out.Name = inst.Label
	if inst.Status == "deleting" {
		out.Deleted = true
		return keep(provider.ReclaimAlreadyGone, "already gone: Vultr is deleting it")
	}

	// 3.
	if why := pick.Mismatch(inst.Label, inst.Created, ipv4String(inst.MainIP)); why != "" {
		return keep(provider.ReclaimKeptChanged, why)
	}

	// 4.
	if code, why := deleteClaim(claimOf(*ls, inst.ID, ipv4String(inst.MainIP), records, audit.Servers), inst, snap, pick); code != "" {
		return keep(code, why)
	}

	// 6 / 7.
	if provablyDaal(inst.Label, inst.Tags) {
		res, found := provider.AuditedResource{}, false
		for _, r := range audit.Resources {
			if r.Kind == provider.KindServer && r.ID == inst.ID {
				res, found = r, true
				break
			}
		}
		if !found {
			return keep(provider.ReclaimKeptUnproven, "refused: the audit did not judge this instance, so it cannot be proven safe to delete")
		}
		p.reclaimServer(ctx, res, snap.claims, rep, &pick)
		return rep, nil
	}
	p.deleteUnmarkedInstance(ctx, pick, rep)
	return rep, nil
}

// deleteClaim is step 4 for an instance: a supplied record (by id,
// relay or address), the audit's in-use verdict, a --claim-server-id, a
// --claim-ip naming its IPv4 or an attached reserved IP's address, or a
// record naming an attached reserved IP. ("", "") when nothing does.
func deleteClaim(ls provider.ListedServer, inst *InstanceInfo, snap auditSnapshot, pick provider.ServerDeletePick) (string, string) {
	claimed := func(why string) (string, string) { return provider.ReclaimKeptClaimed, "refused: " + why }
	if ls.Claim != nil {
		return claimed(fmt.Sprintf("a relay on this device claims it (by %s)", ls.Claim.By))
	}
	if ls.AuditVerdict == string(provider.VerdictInUse) {
		return claimed("the audit found it in use by a relay on this device")
	}
	for _, id := range pick.ClaimServerIDs {
		if id == inst.ID {
			return claimed("a setup on this device names this instance")
		}
	}
	ips := map[string]bool{}
	for _, r := range pick.ClaimIPs {
		ips[r] = true
		if ip := net.ParseIP(r); ip != nil {
			ips[ipv4String(ip)] = true
		}
	}
	if a := ipv4String(inst.MainIP); a != "" && ips[a] {
		return claimed("a relay on this device uses its address " + a)
	}
	if snap.ripErr != nil {
		return provider.ReclaimKeptListUnreadable,
			fmt.Sprintf("refused: the reserved-IP list could not be read (%v), so whether an address attached to it is in use on this device is unknown", snap.ripErr)
	}
	for _, rip := range snap.rips {
		if rip == nil || rip.InstanceID != inst.ID {
			continue
		}
		if _, ok := snap.claims.reservedIPs[rip.ID]; ok {
			return claimed("a relay on this device names reserved IP " + rip.ID + ", which is attached to it")
		}
		if a := ipv4String(rip.IP); a != "" && ips[a] {
			return claimed("a relay on this device uses its reserved IP " + a)
		}
	}
	return "", ""
}

// deleteUnmarkedInstance is step 7: an instance that is not provably
// Daal's. Re-read, re-check, delete the instance alone.
func (p *Provider) deleteUnmarkedInstance(ctx context.Context, pick provider.ServerDeletePick, rep *provider.ReclaimReport) {
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName}
	inst, err := p.c.InstanceByID(ctx, pick.ID)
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
	out.Name = inst.Label
	if why := pick.Mismatch(inst.Label, inst.Created, ipv4String(inst.MainIP)); why != "" {
		out.Code, out.Reason = provider.ReclaimKeptChanged, why
		rep.Add(out)
		return
	}
	if provablyDaal(inst.Label, inst.Tags) {
		out.Code = provider.ReclaimKeptChanged
		out.Reason = "refused: it now carries Daal's ownership tags, so it is not the instance you saw; look again"
		rep.Add(out)
		return
	}
	if err := p.c.InstanceDelete(ctx, inst.ID); err != nil {
		out.Code = provider.ReclaimDeleteFailed
		out.Reason = fmt.Sprintf("refused: delete failed (%v) — it is still running and still billing", err)
		rep.Add(out)
		return
	}
	out.Deleted, out.Code, out.Reason = true, provider.ReclaimDeleted, "deleted; it is no longer billing"
	rep.Add(out)
}

// claimOf is the listed instance as step 4 judges it: a relay-label claim
// on its relay's SECOND instance (the record names another one, and no
// record names this one by id or address) is no claim, so the Servers
// page can delete what it lists as "Second instance for <relay>". Every
// other check of step 4 still runs.
func claimOf(ls provider.ListedServer, id, ipv4 string, records []*provider.OperatorRecord, listed []provider.ListedServer) provider.ListedServer {
	if provider.SpareOfItsRelay(ls.Claim, id, ipv4, records, provider.ListedIDs(listed)) {
		ls.Claim = nil
	}
	return ls
}
