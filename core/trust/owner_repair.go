package trust

import (
	"encoding/json"
	"strings"

	"daal/core/routestore"
)

// THE ONE-TIME OWNER REPAIR (2026-12-10).
//
// Before route ids were kept per publisher (route_ids.go), a second
// relay's file was saved over the first file's same-numbered rows and
// the rows kept the FIRST publisher's id (UpsertRoute did not write
// publisher_id). On the field phone that then let the first publisher's
// refresh merge its address into the second relay's credentials. Rows a
// store holds from then may therefore name the wrong owner.
//
// RepairRouteOwners looks at a store once (PRAGMA user_version marks it
// done) and, for a store that held more than one relay's files, either
// repairs a row's publisher_id where that is provable, or quarantines
// the row (needs_reimport): refused at connect with the existing "needs
// a new file" answer, skipped by everything automatic, and removed when
// a file for it is imported again. A store with at most one owner — a
// phone with one file, the common case — gets no action at all.
//
// It runs ONCE on purpose: on a store that holds two files saved after
// the fix, two packs legitimately number the same routes, and the
// overlap rule below would quarantine rows that are fine.
//
// THE RULES, for a RelayPack row R in pack P, A = R's publisher_id,
// L = labelOwner(R's label):
//
//	L unknown ("?")                                    quarantine
//	L == A, no overlap                                 keep
//	L == A, overlap                                    quarantine
//	L != A, packSigner(P) == L, all of P's rows say L  repair A → L
//	L != A, otherwise                                  quarantine
//
// labelOwner(label) is the one publisher (the phone's own sharing key
// left out) whose display name is the label; none or several is "?".
// A label different from the publisher means the row was last written
// by a FULL file of L (a merge needs the row's publisher to be the
// signer), and a signed mirror document of P binds P to L: those two
// together are the proof a repair needs. Overlap(R): some other pack Q
// holds rows that are not A's (by label) and Q's manifest ids or its
// shared-risk graph name R's manifest id — R's id is one another relay
// numbers too, so whatever R holds may be a mix of the two.
//
// Rows that are not a RelayPack's (pasted links, subscriptions) are
// never looked at.

// PlanOwnerRepair is the pure part of RepairRouteOwners. packSigner
// returns the fingerprint of the pinned, not revoked publisher whose
// valid signed mirror document names the pack, or "".
func PlanOwnerRepair(rows []routestore.RouteRow, pubs []routestore.PublisherRow, ownShareFP string,
	packSigner func(pack string) string) []routestore.OwnerRepairAction {

	byName := map[string][]string{}
	for _, p := range pubs {
		if ownShareFP != "" && strings.EqualFold(p.PublisherID, ownShareFP) {
			continue
		}
		name := strings.TrimSpace(p.DisplayName)
		byName[name] = append(byName[name], p.PublisherID)
	}
	labelOwner := func(label string) string {
		ids := byName[strings.TrimSpace(label)]
		if len(ids) != 1 {
			return ""
		}
		return ids[0]
	}

	var rp []routestore.RouteRow
	owners := map[string]bool{}
	for _, r := range rows {
		if r.RelayPackID == "" || r.NeedsReimport {
			continue
		}
		rp = append(rp, r)
		owners[strings.ToLower(r.PublisherID)] = true
		if l := labelOwner(r.PublisherLabel); l != "" {
			owners[strings.ToLower(l)] = true
		}
	}
	if len(owners) <= 1 {
		return nil
	}

	type pack struct {
		rows  []routestore.RouteRow
		names map[string]bool // manifest ids and shared-risk members
	}
	packs := map[string]*pack{}
	for _, r := range rp {
		pk := packs[r.RelayPackID]
		if pk == nil {
			pk = &pack{names: map[string]bool{}}
			packs[r.RelayPackID] = pk
		}
		pk.rows = append(pk.rows, r)
		pk.names[manifestID(r)] = true
		for _, m := range sharedRiskMembers(r.SharedRiskGraphJSON) {
			pk.names[m] = true
		}
	}
	overlap := func(r routestore.RouteRow) bool {
		mid := manifestID(r)
		for id, q := range packs {
			if id == r.RelayPackID || !q.names[mid] {
				continue
			}
			for _, o := range q.rows {
				if l := labelOwner(o.PublisherLabel); l == "" || !strings.EqualFold(l, r.PublisherID) {
					return true
				}
			}
		}
		return false
	}

	var out []routestore.OwnerRepairAction
	signer := map[string]string{}
	for _, r := range rp {
		l := labelOwner(r.PublisherLabel)
		switch {
		case l == "":
			out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: true})
		case strings.EqualFold(l, r.PublisherID):
			if overlap(r) {
				out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: true})
			}
		default:
			s, ok := signer[r.RelayPackID]
			if !ok && packSigner != nil {
				s = packSigner(r.RelayPackID)
				signer[r.RelayPackID] = s
			}
			uniform := true
			for _, o := range packs[r.RelayPackID].rows {
				if !strings.EqualFold(labelOwner(o.PublisherLabel), l) {
					uniform = false
					break
				}
			}
			if s != "" && strings.EqualFold(s, l) && uniform {
				out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, From: r.PublisherID, To: l})
			} else {
				out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: true})
			}
		}
	}
	return out
}

// RepairRouteOwners runs the one-time owner repair on s, unless it has
// run already. Everything is applied in one transaction with the mark
// that it ran; on an error nothing is changed and the next call tries
// again. Returns the keys repaired and quarantined.
func RepairRouteOwners(s *routestore.Store, ownShareFP string, packSigner func(pack string) string) (repaired, quarantined []string, err error) {
	done, err := s.OwnerRepairDone()
	if err != nil || done {
		return nil, nil, err
	}
	rows, err := s.ListRoutes()
	if err != nil {
		return nil, nil, err
	}
	pubs, err := s.ListPublishers()
	if err != nil {
		return nil, nil, err
	}
	actions := PlanOwnerRepair(rows, pubs, ownShareFP, packSigner)
	if err := s.ApplyOwnerRepair(actions); err != nil {
		return nil, nil, err
	}
	for _, a := range actions {
		if a.Quarantine {
			quarantined = append(quarantined, a.RouteID)
		} else {
			repaired = append(repaired, a.RouteID)
		}
	}
	return repaired, quarantined, nil
}

func manifestID(r routestore.RouteRow) string {
	if r.ManifestRouteID != "" {
		return r.ManifestRouteID
	}
	return r.RouteID
}

// sharedRiskMembers is every member named by a stored shared_risk_graph.
func sharedRiskMembers(graphJSON string) []string {
	var edges []struct {
		Members []string `json:"members"`
	}
	if json.Unmarshal([]byte(graphJSON), &edges) != nil {
		return nil
	}
	var out []string
	for _, e := range edges {
		out = append(out, e.Members...)
	}
	return out
}
