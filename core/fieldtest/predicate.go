//go:build !nofieldtest

package fieldtest

// predicate.go — §1.1: is test mode on, and for which route.

import (
	"strings"
	"time"

	"daal/bundle-go/bundle"
)

// RouteInput is what the predicate reads about one held route.
type RouteInput struct {
	RouteID      string
	TrustState   string
	EngineConfig string // the row's family_specific_config (the signed gate lives there)
	SignedAt     string // RouteEndpointSignedAtKey's value ("" when absent)
	Member       []byte // the stored tester member (nil when none)
}

// Active is the member test mode runs under.
type Active struct {
	RouteID string
	Member  bundle.FieldTestMember
	Until   time.Time // UTC midnight of min(M.until, G.until), inclusive
	SlotRef string    // bundle.FieldTestSlotRef(Member.Slot), 32 hex
}

// UntilDay is the active end date, YYYY-MM-DD.
func (a Active) UntilDay() string { return a.Until.UTC().Format("2006-01-02") }

// Same reports whether a and b name the same member under the same end.
func (a Active) Same(b Active) bool {
	return a.RouteID == b.RouteID && a.Member == b.Member && a.Until.Equal(b.Until)
}

// Verdict is one evaluation of §1.1.
type Verdict struct {
	On     bool
	Active Active
	// Why: a closed word when off — no_member, untrusted, revoked, or
	// bundle.FieldTestMember.Check's (no_gate, report_to, drop_ref,
	// slot, signed_at, gate_too_long, too_far, expired).
	Why string
	// Fail: per route holding a member, why it does not qualify (""
	// for the routes that do).
	Fail map[string]string
	// Matching: the routes whose member passes rules 3–5.
	Matching map[string]bool
}

// WhyUntrusted is the one reason that keeps the member at the OFF
// transition (§1.5: a pending trust prompt keeps it).
const WhyUntrusted = "untrusted"

// TrustOK: the trust states test mode runs under (rule 2).
func TrustOK(state string) bool { return state == "trusted" || state == "tofu" }

// ParseSignedAt reads a RouteEndpointSignedAtKey value (the manifest's
// created_at: RFC 3339, or a bare date).
func ParseSignedAt(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// Evaluate is §1.1 rules 2–7 over the held routes (rule 1, the build,
// is this package being compiled). revoked holds the slot refs of the
// local revoked list. If several routes qualify, the active member is
// the one with the latest end, ties broken by the smallest route id.
func Evaluate(routes []RouteInput, revoked map[string]bool, now time.Time) Verdict {
	v := Verdict{Fail: map[string]string{}, Matching: map[string]bool{}}
	for _, r := range routes {
		if len(r.Member) == 0 {
			continue
		}
		m, err := bundle.ParseFieldTestMemberJSON(r.Member)
		if err != nil {
			// A malformed member is absent (§1.2).
			continue
		}
		g, gerr := bundle.FieldTestGateFromEngineConfig(r.EngineConfig)
		if gerr != nil {
			g = nil
		}
		if m.Matches(g) {
			v.Matching[r.RouteID] = true
		}
		why := ""
		var until time.Time
		switch {
		case !TrustOK(r.TrustState):
			why = WhyUntrusted
		default:
			var ok bool
			until, ok, why = m.Check(g, ParseSignedAt(r.SignedAt), now)
			if ok && revoked[bundle.FieldTestSlotRef(m.Slot)] {
				ok, why = false, "revoked"
			}
			if ok {
				why = ""
			}
		}
		v.Fail[r.RouteID] = why
		if why != "" {
			continue
		}
		cand := Active{RouteID: r.RouteID, Member: *m, Until: until, SlotRef: bundle.FieldTestSlotRef(m.Slot)}
		if !v.On || until.After(v.Active.Until) || (until.Equal(v.Active.Until) && r.RouteID < v.Active.RouteID) {
			v.On, v.Active = true, cand
		}
	}
	if !v.On {
		v.Why = "no_member"
		for _, id := range sortedKeys(v.Fail) {
			if w := v.Fail[id]; w != "" {
				v.Why = w
				break
			}
		}
	}
	return v
}
