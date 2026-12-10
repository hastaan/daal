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
// overlap rule below would quarantine rows that are fine. Every save
// waits for it (StoreAdapter.EnsureOwnerRepair), so no file of this
// build is saved beside rows it has not looked at.
//
// THE RULES, for a RelayPack row R in pack P, A = R's publisher_id,
// L = labelOwner(R's label), S = packSigner(P):
//
//	S known, S != A, L unknown or S, P's labels agree  repair A → S
//	S known, S != A, otherwise                         quarantine
//	L known, L != A                                    quarantine
//	L unknown, S unknown                               quarantine
//	L == A or S == A, no overlap                       keep
//	L == A or S == A, overlap                          quarantine
//
// labelOwner(label) is the one publisher (the phone's own sharing key
// left out) whose display name is the label; none or several (two
// relays that kept the default name) is unknown. packSigner(P) is the
// pinned publisher whose signed mirror document names P. A row's pack
// id is written by the file that last wrote the row — a merge writes
// the merging publisher's pack — so a row in S's pack was last written
// whole by S's file: that, with a label that does not say otherwise,
// is the proof a repair needs. A label different from the publisher
// with no such proof is a row nobody can be sure of. Overlap(R): some
// other pack Q holds rows whose owner (by Q's signer, else by label)
// is not A or is unknown, and Q's manifest ids or its shared-risk graph
// name R's manifest id — R's id is one another relay numbers too, so
// whatever R holds may be a mix of the two.
//
// A store is looked at only when it held more than one owner: the
// publisher ids on its rows, the owners its labels name, the signers
// of its packs — and, when one publisher's rows span several packs, a
// pinned publisher holding no row at all (the overwrite left every row
// under the first publisher's id; without documents, the rows alone
// cannot tell the two apart).
//
// Rows that are not a RelayPack's (pasted links, subscriptions) are
// never looked at.
//
// What it cannot see: a second relay EVERY one of whose rows a later
// refresh of the first relay merged (no row is left in its pack, and
// nothing stored says which rows took its credentials). Guessing would
// take the first relay's healthy routes too, so those rows are left;
// the second relay's file imports again as usual (no live row holds its
// pack) and the first relay's file, imported again, replaces them.

// PlanOwnerRepair is the pure part of RepairRouteOwners. packSigner
// returns the fingerprint of the pinned, not revoked publisher whose
// valid signed mirror document names the pack, or "".
func PlanOwnerRepair(rows []routestore.RouteRow, pubs []routestore.PublisherRow, ownShareFP string,
	packSigner func(pack string) string) []routestore.OwnerRepairAction {

	isOwn := func(id string) bool { return ownShareFP != "" && strings.EqualFold(id, ownShareFP) }
	byName := map[string][]string{}
	for _, p := range pubs {
		if isOwn(p.PublisherID) {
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
	signers := map[string]string{}
	signer := func(pack string) string {
		s, ok := signers[pack]
		if !ok {
			if packSigner != nil {
				s = packSigner(pack)
			}
			signers[pack] = s
		}
		return s
	}
	eq := strings.EqualFold

	var rp []routestore.RouteRow
	owners := map[string]bool{}
	holders := map[string]bool{}
	packsOf := map[string]map[string]bool{}
	for _, r := range rows {
		holders[strings.ToLower(r.PublisherID)] = true
		if r.RelayPackID == "" || r.NeedsReimport {
			continue
		}
		rp = append(rp, r)
		a := strings.ToLower(r.PublisherID)
		owners[a] = true
		if l := labelOwner(r.PublisherLabel); l != "" {
			owners[strings.ToLower(l)] = true
		}
		if s := signer(r.RelayPackID); s != "" {
			owners[strings.ToLower(s)] = true
		}
		if packsOf[a] == nil {
			packsOf[a] = map[string]bool{}
		}
		packsOf[a][r.RelayPackID] = true
	}
	spans := false
	for _, ps := range packsOf {
		if len(ps) > 1 {
			spans = true
		}
	}
	if spans {
		for _, p := range pubs {
			if isOwn(p.PublisherID) || p.TrustLevel == "revoked" || p.KeyStatus == "revoked" ||
				holders[strings.ToLower(p.PublisherID)] {
				continue
			}
			owners[strings.ToLower(p.PublisherID)] = true
		}
	}
	if len(owners) <= 1 {
		return nil
	}

	// owner is who a row belongs to by the store's evidence: its pack's
	// signer when its label does not say otherwise, else its label's
	// owner; "" when that is unknown or contradictory.
	owner := func(r routestore.RouteRow) string {
		l := labelOwner(r.PublisherLabel)
		if s := signer(r.RelayPackID); s != "" {
			if l == "" || eq(l, s) {
				return s
			}
			return ""
		}
		return l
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
				if w := owner(o); w == "" || !eq(w, r.PublisherID) {
					return true
				}
			}
		}
		return false
	}
	labelsAgree := func(packID, s string) bool {
		for _, o := range packs[packID].rows {
			if l := labelOwner(o.PublisherLabel); l != "" && !eq(l, s) {
				return false
			}
		}
		return true
	}

	var out []routestore.OwnerRepairAction
	quarantine := func(r routestore.RouteRow) {
		out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, Quarantine: true})
	}
	for _, r := range rp {
		a, l, s := r.PublisherID, labelOwner(r.PublisherLabel), signer(r.RelayPackID)
		switch {
		case s != "" && !eq(s, a):
			if (l == "" || eq(l, s)) && labelsAgree(r.RelayPackID, s) {
				out = append(out, routestore.OwnerRepairAction{RouteID: r.RouteID, From: a, To: s})
			} else {
				quarantine(r)
			}
		case l != "" && !eq(l, a):
			quarantine(r)
		case l == "" && s == "":
			quarantine(r)
		default:
			if overlap(r) {
				quarantine(r)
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
	applied, err := s.ApplyOwnerRepairOnce(actions)
	if err != nil || !applied {
		// Not applied: another caller ran it meanwhile.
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
