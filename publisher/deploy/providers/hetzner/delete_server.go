package hetzner

import (
	"context"
	"errors"
	"fmt"
	"net"

	"daal/publisher/deploy/provider"
)

// account-delete-server, Hetzner half: delete ONE server a person
// picked on the Servers page, Daal's or not.
//
// The page is a picture of the past. Everything is decided again here,
// against a fresh read of the whole account (the same read account-audit
// --with-servers makes), and a refusal deletes nothing:
//
//  1. the server list cannot be read            -> kept_list_unreadable
//  2. the id is gone, or already being deleted  -> already_gone
//  3. name / created second / IPv4 differ       -> kept_changed
//  4. anything the caller holds claims it       -> kept_claimed
//  5. Hetzner's delete protection is on         -> kept_protected
//  6. provably Daal's: reclaim's server delete and its sweep
//  7. otherwise: re-read, delete the server alone, then only its own
//     daal-relay-<id> firewall (kept when another server sits behind it).
//     No key, no address: those are not provably anyone's.
//  8. a primary IPv4 that outlives the server is named in a warning.

var _ provider.AccountServerDeleter = (*Provider)(nil)

// statusDeleting is Hetzner's status for a server whose delete is
// already under way.
const statusDeleting = "deleting"

// DeleteAccountServer implements provider.AccountServerDeleter.
func (p *Provider) DeleteAccountServer(ctx context.Context, records []*provider.OperatorRecord, pick provider.ServerDeletePick) (*provider.ReclaimReport, error) {
	rep := provider.NewReclaimReport("hetzner")
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName}
	keep := func(code, reason string) (*provider.ReclaimReport, error) {
		out.Code, out.Reason = code, reason
		rep.Add(out)
		return rep, nil
	}

	// 1. One fresh read of the account.
	audit, snap, err := p.auditAccountSnap(ctx, records, true)
	if err != nil {
		return keep(provider.ReclaimKeptListUnreadable,
			fmt.Sprintf("refused: the account's server list could not be read (%v); nothing was deleted", err))
	}
	if !audit.ServerListComplete {
		return keep(provider.ReclaimKeptListUnreadable, "refused: the account's server list could not be read; nothing was deleted")
	}

	// 2. Find it in that read.
	var ls *provider.ListedServer
	for i := range audit.Servers {
		if audit.Servers[i].ID == pick.ID {
			ls = &audit.Servers[i]
			break
		}
	}
	var srv *ServerInfo
	for _, s := range snap.servers {
		if s != nil && s.ID == pick.ID {
			srv = s
			break
		}
	}
	if ls == nil || srv == nil {
		out.Deleted = true
		return keep(provider.ReclaimAlreadyGone, "already gone")
	}
	out.Name = srv.Name
	if srv.Status == statusDeleting {
		out.Deleted = true
		return keep(provider.ReclaimAlreadyGone, "already gone: Hetzner is deleting it")
	}

	// 3. Still the server the person saw.
	if why := pick.Mismatch(srv.Name, srv.Created, ipv4String(srv.PublicIP)); why != "" {
		return keep(provider.ReclaimKeptChanged, why)
	}

	// 4. Nothing the caller holds claims it.
	if code, why := deleteClaim(claimOf(*ls, srv.ID, ipv4String(srv.PublicIP), records, audit.Servers), srv, snap, pick); code != "" {
		return keep(code, why)
	}

	// 5. Hetzner's own protection.
	if srv.DeleteProtected {
		return keep(provider.ReclaimKeptProtected, "refused: delete protection is on for this server")
	}

	// 6 / 7.
	if provablyDaal(srv.Name, srv.Labels) {
		res, found := provider.AuditedResource{}, false
		for _, r := range audit.Resources {
			if r.Kind == provider.KindServer && r.ID == srv.ID {
				res, found = r, true
				break
			}
		}
		if !found {
			// A provable server is always marked, so the audit lists
			// it. If it does not, something disagrees: refuse.
			return keep(provider.ReclaimKeptUnproven, "refused: the audit did not judge this server, so it cannot be proven safe to delete")
		}
		p.reclaimServer(ctx, res, snap.claims, rep, &pick)
	} else {
		p.deleteUnmarkedServer(ctx, pick, rep)
	}

	// 8. A primary IPv4 Hetzner keeps after the server is gone bills on.
	if rep.ServerDeletedByThisRun(pick.ID) && ls.PrimaryIPv4ID != "" && !ls.PrimaryIPv4AutoDelete {
		rep.Warnf("primary_ip_left:%s", ls.PrimaryIPv4ID)
	}
	return rep, nil
}

// deleteClaim says whether anything the caller holds claims the server
// (step 4): a supplied record (by id, relay or address), the audit's
// in-use verdict, a --claim-server-id, a --claim-ip naming its IPv4 or
// an attached floating IP's address, or a record naming an attached
// floating IP. ("", "") when nothing does. An attached floating IP
// whose address cannot be read is a refusal too: it might be claimed.
func deleteClaim(ls provider.ListedServer, srv *ServerInfo, snap auditSnapshot, pick provider.ServerDeletePick) (string, string) {
	claimed := func(why string) (string, string) { return provider.ReclaimKeptClaimed, "refused: " + why }
	if ls.Claim != nil {
		return claimed(fmt.Sprintf("a relay on this device claims it (by %s)", ls.Claim.By))
	}
	if ls.AuditVerdict == string(provider.VerdictInUse) {
		return claimed("the audit found it in use by a relay on this device")
	}
	for _, id := range pick.ClaimServerIDs {
		if id == srv.ID {
			return claimed("a setup on this device names this server")
		}
	}
	ips := claimIPSet(pick.ClaimIPs)
	if a := ipv4String(srv.PublicIP); a != "" && ips[a] {
		return claimed("a relay on this device uses its address " + a)
	}

	// Attached floating IPs: what the server says, and what the address
	// list says, together.
	attached := map[string]bool{}
	for _, id := range srv.FloatingIPIDs {
		attached[id] = true
	}
	byID := map[string]*FloatingIPInfo{}
	for _, f := range snap.fips {
		if f == nil {
			continue
		}
		byID[f.ID] = f
		if f.ServerID == srv.ID {
			attached[f.ID] = true
		}
	}
	for id := range attached {
		if _, ok := snap.claims.floatingIPs[id]; ok {
			return claimed("a relay on this device names floating IP " + id + ", which is attached to it")
		}
		f := byID[id]
		if f == nil {
			return provider.ReclaimKeptListUnreadable,
				"refused: floating IP " + id + " is attached to it and its address could not be read, so whether a relay on this device uses it is unknown"
		}
		if a := ipv4String(f.IP); a != "" && ips[a] {
			return claimed("a relay on this device uses its floating IP " + a)
		}
	}
	return "", ""
}

// claimIPSet normalises --claim-ip values, so "203.0.113.007"-style or
// IPv4-in-IPv6 spellings still match.
func claimIPSet(raw []string) map[string]bool {
	set := map[string]bool{}
	for _, r := range raw {
		set[r] = true
		if ip := net.ParseIP(r); ip != nil {
			set[ipv4String(ip)] = true
		}
	}
	return set
}

// deleteUnmarkedServer is step 7: a server that is not provably Daal's.
// Re-read, re-check, delete the server alone, then its own per-server
// firewall. No key and no address is touched: nothing proves whose they
// are.
func (p *Provider) deleteUnmarkedServer(ctx context.Context, pick provider.ServerDeletePick, rep *provider.ReclaimReport) {
	out := provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName}
	srv, err := p.c.ServerByID(ctx, pick.ID)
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
	out.Name = srv.Name
	if why := pick.Mismatch(srv.Name, srv.Created, ipv4String(srv.PublicIP)); why != "" {
		out.Code, out.Reason = provider.ReclaimKeptChanged, why
		rep.Add(out)
		return
	}
	if provablyDaal(srv.Name, srv.Labels) {
		out.Code = provider.ReclaimKeptChanged
		out.Reason = "refused: it now carries Daal's ownership labels, so it is not the server you saw; look again"
		rep.Add(out)
		return
	}
	if srv.DeleteProtected {
		out.Code, out.Reason = provider.ReclaimKeptProtected, "refused: delete protection is on for this server"
		rep.Add(out)
		return
	}
	if err := p.c.ServerDelete(ctx, srv.ID); err != nil {
		out.Code = provider.ReclaimDeleteFailed
		out.Reason = fmt.Sprintf("refused: delete failed (%v) — it is still running and still billing", err)
		rep.Add(out)
		return
	}
	out.Deleted, out.Code, out.Reason = true, provider.ReclaimDeleted, "deleted; it is no longer billing"
	rep.Add(out)
	p.sweepServerFirewall(ctx, srv.ID, rep)
}

// claimOf is the listed server as step 4 judges it: a relay-label claim
// on its relay's SECOND server (the record names another one, and no
// record names this one by id or address) is no claim, so the Servers
// page can delete what it lists as "Second server for <relay>". Every
// other check of step 4 still runs.
func claimOf(ls provider.ListedServer, id, ipv4 string, records []*provider.OperatorRecord, listed []provider.ListedServer) provider.ListedServer {
	if provider.SpareOfItsRelay(ls.Claim, id, ipv4, records, provider.ListedIDs(listed)) {
		ls.Claim = nil
	}
	return ls
}
