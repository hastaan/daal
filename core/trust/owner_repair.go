package trust

import (
	"strings"

	"daal/core/routestore"
)

// THE ONE-TIME OWNER REPAIR (2026-12-10, narrowed the same day).
//
// Before route ids were kept per publisher (route_ids.go), a second
// relay's file was saved over the first file's same-numbered rows and
// the rows kept the FIRST publisher's id (UpsertRoute did not write
// publisher_id), with the SECOND file's label and pack. Rows a store
// holds from then may therefore name the wrong owner.
//
// A phone that only ever held one relay's file must lose nothing to
// this: no working route, id, standby key, pin or history. So the
// repair acts only on what it can prove from the store, and when it
// cannot prove damage it keeps the row. It runs once per store
// (PRAGMA user_version; routestore ApplyOwnerRepairOnce) and does two
// things, in one transaction:
//
//  1. THE LABEL RULE. A RelayPack row that is live (not quarantined,
//     not revoked) and not under the phone's own sharing key is
//     quarantined (needs_reimport) only when its trimmed label is not
//     empty, differs from the name of the publisher the row names, and
//     is the name of exactly one OTHER publisher on the phone (the own
//     sharing key left out). That is the overwrite's mark: the label
//     came from the second file, the id stayed the first one's. A
//     quarantined row is refused at connect with the "needs a new file"
//     answer, shown as such (never as healthy), skipped by everything
//     automatic, and removed when that file is imported again (core/
//     trust SaveImport removeSuperseded: by its label).
//
//  2. THE MARK. Every RelayPack row the store holds is marked
//     owner_unchecked. Nothing about the route changes; the next save of
//     the row by its own publisher clears the mark. A file whose signed
//     name such rows carry may take back a relay pack they sit in
//     (checkRouteOwners), and those copies are then removed: that is how
//     a relay whose every row the old build saved under the first
//     relay's id (both kept the same name, so the label rule cannot see
//     it) gets its file in again.
//
// WHY ONLY THE LABEL. The rows never recorded which key wrote them. A
// pack's mirror document is not covered by manifest.sig (any file can
// carry any document), the overlap of route numbers is what every two
// relays share, and pinned publishers holding no row are common (the
// Tier-1 pins). None of those proves anything, so none is used. The
// label is not proof of ownership either, which is why it is only ever
// used to QUARANTINE (the safe direction): the repair never moves a row
// to another publisher.
//
// WHAT IT CANNOT SEE, and how each case recovers:
//
//   - Two relays with the same name (the wizard's default): no label
//     rule, every row is kept; the mark lets the second relay's file in
//     again and removes the copies it replaces.
//   - A HYBRID row: the first relay's later refresh merged its address
//     into a row holding the second relay's credentials, and wrote its
//     own label and pack back. Nothing signed tells it from a healthy
//     row, so it is kept. It cannot carry traffic (the first relay's
//     server refuses the second relay's credentials), and the first
//     relay's file, imported again, rewrites it in place (RouteIDFor
//     finds it under the first relay's id).
//
// FALSE QUARANTINE on a one-relay phone is possible in two cases, both
// recovered by importing that relay's file again and shown as "Ask for a
// new file", never as healthy: (a) the relay once used a name that
// another publisher on the phone carries now; (b) a key rotation from
// before the fix that also changed the relay's name (pins of that time
// kept no rotation chain, and the relay tooling never emits rotation
// files, so this should not exist in the field).
//
// THE MARK'S WINDOW: on a store from before the fix, before a relay's
// next save, a malicious pinned publisher that copies that relay's pack
// id AND its exact name could have the relay's unchecked rows in that
// pack removed and take the pack; the relay's refresh is then refused
// until that file is removed. No credentials are taken over.
//
// Version 1 of this repair (two test phones) applied broader rules; on
// such a store only the mark is added, and its quarantines wait for
// re-imports like any other.

// PlanOwnerRepair is the pure part of RepairRouteOwners: the label rule.
// Every action is a quarantine.
func PlanOwnerRepair(rows []routestore.RouteRow, pubs []routestore.PublisherRow, ownShareFP string) []routestore.OwnerRepairAction {
	isOwn := func(id string) bool { return ownShareFP != "" && strings.EqualFold(id, ownShareFP) }
	nameOf := map[string]string{}
	byName := map[string][]string{}
	for _, p := range pubs {
		name := strings.TrimSpace(p.DisplayName)
		nameOf[strings.ToLower(p.PublisherID)] = name
		if isOwn(p.PublisherID) || name == "" {
			continue
		}
		byName[name] = append(byName[name], strings.ToLower(p.PublisherID))
	}
	var out []routestore.OwnerRepairAction
	for _, r := range rows {
		if r.RelayPackID == "" || r.NeedsReimport || strings.EqualFold(r.TrustState, "revoked") || isOwn(r.PublisherID) {
			continue
		}
		label := strings.TrimSpace(r.PublisherLabel)
		pid := strings.ToLower(r.PublisherID)
		if label == "" || label == nameOf[pid] {
			continue
		}
		others := 0
		for _, id := range byName[label] {
			if id != pid {
				others++
			}
		}
		if others == 1 {
			out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: true})
		}
	}
	return out
}

// RepairRouteOwners runs the one-time owner repair on s, unless it has
// run already: the label rule on a store it never saw (version 0), the
// owner_unchecked mark on any store below version 2. Everything is
// applied in one transaction with the version; on an error nothing is
// changed and the next call tries again. Returns the keys quarantined.
func RepairRouteOwners(s *routestore.Store, ownShareFP string) (quarantined []string, err error) {
	v, err := s.OwnerRepairVersion()
	if err != nil {
		return nil, err
	}
	if done, err := s.OwnerRepairDone(); err != nil || done {
		return nil, err
	}
	var actions []routestore.OwnerRepairAction
	if v < 1 {
		rows, err := s.ListRoutes()
		if err != nil {
			return nil, err
		}
		pubs, err := s.ListPublishers()
		if err != nil {
			return nil, err
		}
		actions = PlanOwnerRepair(rows, pubs, ownShareFP)
	}
	applied, err := s.ApplyOwnerRepairOnce(actions)
	if err != nil || !applied {
		// Not applied: another caller ran it meanwhile.
		return nil, err
	}
	for _, a := range actions {
		quarantined = append(quarantined, a.RouteID)
	}
	return quarantined, nil
}
