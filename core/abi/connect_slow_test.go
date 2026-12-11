package abi

import "testing"

// AC-39: a tor route goes after every other route, after the Cloudflare
// way in too, unless it is the route that carried here last.
func TestSlowLast_TorGoesLast(t *testing.T) {
	ids := func(cs []autoCandidate) []string {
		out := []string{}
		for _, c := range cs {
			out = append(out, c.routeID)
		}
		return out
	}
	tor := autoCandidate{routeID: "tor", slowStart: true, why: AutoWhyRanked}
	cdn := autoCandidate{routeID: "cdn", cdn: true, why: AutoWhyRanked}
	a := autoCandidate{routeID: "a", why: AutoWhyRanked}
	failed := autoCandidate{routeID: "failed", why: AutoWhyFailedHere}

	if got := ids(slowLast(cdnLast([]autoCandidate{tor, cdn, a, failed}))); !eq(got, []string{"a", "failed", "cdn", "tor"}) {
		t.Fatalf("order %v, want a failed cdn tor", got)
	}
	// The route that carried here last keeps its place.
	won := tor
	won.why = AutoWhyCarriedHere
	if got := ids(slowLast(cdnLast([]autoCandidate{won, a, cdn}))); !eq(got, []string{"tor", "a", "cdn"}) {
		t.Fatalf("order %v, want tor (carried here) a cdn", got)
	}
	// Carried here but not first: still last.
	if got := ids(slowLast([]autoCandidate{a, won})); !eq(got, []string{"a", "tor"}) {
		t.Fatalf("order %v", got)
	}
	if !profileSlowStart([]byte(`{"type":"tor","executable_path":"x"}`)) || profileSlowStart([]byte(`{"type":"vless"}`)) || profileSlowStart([]byte(`nope`)) {
		t.Fatal("profileSlowStart")
	}
}
