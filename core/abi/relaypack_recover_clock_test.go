package abi

import (
	"testing"

	"daal/core/refresh"
)

// CLOCK-REASON: a pack refused only for the phone's date gives the walk
// the "clock" answer, ahead of a rejection or an unreachable mirror of
// another pack; a pack that did update still wins.
func TestRecoverSummary_ClockReason(t *testing.T) {
	clock := refresh.RelayPackResult{RelayPackID: "p1", Outcome: refresh.OutcomeFreshnessClock}
	for name, tc := range map[string]struct {
		in   []refresh.RelayPackResult
		want string
	}{
		"alone":            {[]refresh.RelayPackResult{clock}, RecoverClock},
		"beside rejected":  {[]refresh.RelayPackResult{{RelayPackID: "p2", Outcome: refresh.OutcomeFreshnessRejected}, clock}, RecoverClock},
		"beside unreached": {[]refresh.RelayPackResult{{RelayPackID: "p2", Outcome: refresh.OutcomeFreshnessUnreachable}, clock}, RecoverClock},
		"beside updated":   {[]refresh.RelayPackResult{clock, {RelayPackID: "p2", Outcome: refresh.OutcomeFreshnessOK, Applied: true}}, RecoverUpdated},
	} {
		got, outcome, _ := recoverSummary(tc.in)
		if got != tc.want {
			t.Errorf("%s: state %q, want %q", name, got, tc.want)
		}
		if got == RecoverClock && outcome != refresh.OutcomeFreshnessClock {
			t.Errorf("%s: outcome %q", name, outcome)
		}
	}
}
