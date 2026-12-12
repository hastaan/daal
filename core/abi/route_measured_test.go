package abi

import (
	"testing"

	"daal/core/netmem"
)

// Wave 10, F2: "carried here" is judged per route. A way that carried
// here only on one of its records (its standby address, a cut hello)
// and then fails once on another reads as one that worked here and
// whose latest try failed, as a way that carried directly does. Two
// failures since that carry, or a way that never carried here at all,
// read failing.

func TestRouteMeasured_OneFailureAfterAVariantCarryIsWorkedBefore(t *testing.T) {
	v := netmem.VariantKey("r1", "a:standby")
	mem := map[string]netmem.RouteMemory{
		"r1": {FailedSeq: 5, Failed: 1, FailStreak: 1},
		v:    {CarriedSeq: 3, Carried: 1, Samples: 1, SetupMs: 190, Speed: "good"},
	}
	got := routeMeasured(mem, "r1")
	if got.Grade != netmem.GradeGood || !got.LastFailed || got.Carried != 1 || got.Failed != 1 {
		t.Fatalf("one failure after a standby carry: %+v", got)
	}
}

func TestRouteMeasured_TwoFailuresAfterAVariantCarryIsFailing(t *testing.T) {
	v := netmem.VariantKey("r1", "a:standby")
	mem := map[string]netmem.RouteMemory{
		"r1": {FailedSeq: 6, Failed: 2, FailStreak: 2},
		v:    {CarriedSeq: 3, Carried: 1, Samples: 1, SetupMs: 190, Speed: "good"},
	}
	if got := routeMeasured(mem, "r1"); got.Grade != netmem.GradeFailing || !got.LastFailed {
		t.Fatalf("two failures after a standby carry: %+v", got)
	}
}

// One failure on each of two records since the route last carried is
// two failures in a row for the way.
func TestRouteMeasured_FailuresOnTwoRecordsAfterTheCarryAreFailing(t *testing.T) {
	v := netmem.VariantKey("r1", "a:standby")
	d := netmem.VariantKey("r1", "d:x")
	mem := map[string]netmem.RouteMemory{
		"r1": {FailedSeq: 7, Failed: 1, FailStreak: 1},
		v:    {CarriedSeq: 3, Carried: 1, Speed: "good", Samples: 1},
		d:    {FailedSeq: 5, Failed: 1, FailStreak: 1},
	}
	if got := routeMeasured(mem, "r1"); got.Grade != netmem.GradeFailing {
		t.Fatalf("a failure on two records since the carry: %+v", got)
	}
}

// F3: Reality never carried on this network on any record: one failure
// at its file's address is "did not work here", true and unchanged.
func TestRouteMeasured_NeverCarriedAnywhereIsFailingAfterOne(t *testing.T) {
	mem := map[string]netmem.RouteMemory{
		"r1": {FailedSeq: 5, Failed: 1, FailStreak: 1},
	}
	if got := routeMeasured(mem, "r1"); got.Grade != netmem.GradeFailing || !got.LastFailed {
		t.Fatalf("never carried here: %+v", got)
	}
	// A variant that only failed too changes nothing.
	mem[netmem.VariantKey("r1", "a:standby")] = netmem.RouteMemory{FailedSeq: 6, Failed: 1, FailStreak: 1}
	if got := routeMeasured(mem, "r1"); got.Grade != netmem.GradeFailing {
		t.Fatalf("never carried on any record: %+v", got)
	}
}

// F2's WebSocket TLS row: it carried on its own record, then failed once.
func TestRouteMeasured_DirectCarryThenOneFailureUnchanged(t *testing.T) {
	mem := map[string]netmem.RouteMemory{
		"r1": {CarriedSeq: 1, Carried: 1, Speed: "good", Samples: 1, FailedSeq: 5, Failed: 1, FailStreak: 1},
	}
	if got := routeMeasured(mem, "r1"); got.Grade != netmem.GradeGood || !got.LastFailed {
		t.Fatalf("direct carry, then one failure: %+v", got)
	}
}

func TestRouteMeasured_AHelloVariantFailingOnceAfterAPlainCarry(t *testing.T) {
	mem := map[string]netmem.RouteMemory{
		"r1":                           {CarriedSeq: 2, Carried: 1, Speed: "good", Samples: 1},
		netmem.VariantKey("r1", "d:x"): {FailedSeq: 4, Failed: 1, FailStreak: 1},
	}
	got := routeMeasured(mem, "r1")
	if got.Grade != netmem.GradeGood || !got.LastFailed || got.Failed != 1 {
		t.Fatalf("a hello variant failing once after a plain carry: %+v", got)
	}
}
