package abi

import "encoding/json"

// AC-39. A route whose outbound needs far longer than a handshake before
// it can carry (engine proof_singbox.go SlowStart: tor, whose attempt
// gets 90 s, not the pass's few seconds) goes after every other route of
// the automatic connect's order — after the way in through Cloudflare
// too (cdnLast) — so it can never hold a pass for minutes ahead of a
// route that works. As with cdnLast, one exception: a slow route that is
// first because it is the route that carried here last keeps its place.

// profileSlowStart reports whether a route's stored outbound is one the
// engine proves as a slow start (its "type" is tor).
func profileSlowStart(profile []byte) bool {
	var p struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(profile, &p) != nil {
		return false
	}
	return p.Type == "tor"
}

// slowLast moves the slow-start candidates to the end, keeping the order
// within both groups; a slow route first in the order because it carried
// here last stays first.
func slowLast(cands []autoCandidate) []autoCandidate {
	var fast, slow []autoCandidate
	for i, cd := range cands {
		if cd.slowStart && !(i == 0 && cd.why == AutoWhyCarriedHere) {
			slow = append(slow, cd)
			continue
		}
		fast = append(fast, cd)
	}
	return append(fast, slow...)
}
