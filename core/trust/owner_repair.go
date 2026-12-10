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
// (PRAGMA user_version; routestore ApplyOwnerRepairOnce), in one
// transaction, and does one thing:
//
// THE LABEL RULE. A RelayPack row that is live (not quarantined, not
// revoked) and not under the phone's own sharing key is quarantined
// (needs_reimport) only when its trimmed label is not empty, differs
// from the name of the publisher the row names, and is the name of
// exactly one OTHER publisher on the phone (the own sharing key left
// out). That is the overwrite's mark: the label came from the second
// file, the id stayed the first one's. The row's quarantine_owner is
// set to that other publisher: its file, imported again (or refreshed),
// removes the row (routestore DeleteSuperseded), whatever its name is
// by then; a save by the publisher the row names never does, so the
// second relay's "Ask for a new file" card stays until its own file
// comes. A quarantined row is refused at connect with the "needs a new
// file" answer, shown as such (never as healthy), and skipped by
// everything automatic.
//
// On a store the repair's first build saw (version 1, the two test
// phones), no new row is quarantined; the rule only names the owner of
// rows that build quarantined, where it can.
//
// WHY ONLY THE LABEL. The rows never recorded which key wrote them. A
// pack's mirror document is not covered by manifest.sig, the overlap of
// route numbers is what every two relays share, and pinned publishers
// holding no row are common (the Tier-1 pins). None of those proves
// anything, so none is used. The label is not proof of ownership
// either, which is why it is only ever used to QUARANTINE (the safe
// direction) and to say whose file clears the quarantine: the repair
// never moves a row to another publisher, and no file ever gets into
// a relay pack another publisher's live rows hold because of a label.
//
// WHAT IT CANNOT SEE, and how each case recovers:
//
//   - Two relays with the same name (the wizard's default): no label
//     rule, every row is kept as it is. The second relay's file is
//     refused while the first relay's card holds its pack, and the
//     refusal names that card (importer.ReasonPackHeldByOtherCard) when
//     the second relay's key is pinned here; the add sheet offers to
//     replace it, and the engine removes the card only once the file is
//     saved (importer.ImportReplacing). Removing that card by hand and
//     importing both files again recovers too.
//   - A HYBRID row: the first relay's later refresh merged its address
//     into a row holding the second relay's credentials, and wrote its
//     own label and pack back. Nothing signed tells it from a healthy
//     row, so it is kept. It cannot carry traffic (the first relay's
//     server refuses the second relay's credentials), and the first
//     relay's file, imported again, rewrites it in place (RouteIDFor
//     finds it under the first relay's id).
//
// FALSE QUARANTINE on a one-relay phone is possible in two cases, both
// shown as "Ask for a new file", never as healthy: (a) the relay once
// used a name that another publisher on the phone carries now (the
// row waits for that publisher's file, or for Remove file); (b) a key
// rotation from before the fix that also changed the relay's name
// (pins of that time kept no rotation chain, and the relay tooling
// never emits rotation files, so this should not exist in the field).

// PlanOwnerRepair is the pure part of RepairRouteOwners: the label
// rule. For a live row it gives a quarantine naming the other publisher
// as the row's owner; for a row already quarantined without an owner,
// only the owner.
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
		byName[name] = append(byName[name], p.PublisherID)
	}
	var out []routestore.OwnerRepairAction
	for _, r := range rows {
		if r.RelayPackID == "" || strings.EqualFold(r.TrustState, "revoked") || isOwn(r.PublisherID) {
			continue
		}
		if r.NeedsReimport && r.QuarantineOwner != "" {
			continue
		}
		label := strings.TrimSpace(r.PublisherLabel)
		pid := strings.ToLower(r.PublisherID)
		if label == "" || label == nameOf[pid] {
			continue
		}
		var others []string
		for _, id := range byName[label] {
			if !strings.EqualFold(id, pid) {
				others = append(others, id)
			}
		}
		if len(others) == 1 {
			out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: !r.NeedsReimport, Owner: others[0]})
		}
	}
	return out
}

// RepairRouteOwners runs the one-time owner repair on s, unless it has
// run already: the label rule's quarantines on a store it never saw
// (version 0), the owners of rows already quarantined on any store
// below the current version. Everything is applied in one transaction
// with the version; on an error nothing is changed and the next call
// tries again. Returns the keys quarantined.
func RepairRouteOwners(s *routestore.Store, ownShareFP string) (quarantined []string, err error) {
	v, err := s.OwnerRepairVersion()
	if err != nil {
		return nil, err
	}
	if done, err := s.OwnerRepairDone(); err != nil || done {
		return nil, err
	}
	rows, err := s.ListRoutes()
	if err != nil {
		return nil, err
	}
	pubs, err := s.ListPublishers()
	if err != nil {
		return nil, err
	}
	var actions []routestore.OwnerRepairAction
	for _, a := range PlanOwnerRepair(rows, pubs, ownShareFP) {
		if a.Quarantine && v >= 1 {
			continue
		}
		actions = append(actions, a)
	}
	applied, err := s.ApplyOwnerRepairOnce(actions)
	if err != nil || !applied {
		// Not applied: another caller ran it meanwhile.
		return nil, err
	}
	for _, a := range actions {
		if a.Quarantine {
			quarantined = append(quarantined, a.RouteID)
		}
	}
	return quarantined, nil
}
