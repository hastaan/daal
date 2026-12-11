package engine

import (
	"os"
	"testing"
)

// skipMuxUnderRace skips a test that dials a multiplexed (h2mux)
// outbound when it runs under the race detector (backlog MP-41,
// RACE-SINGMUX). Under `-race -tags singbox` a data race fires that was
// put down to the upstream sing-mux library; which test trips it, and
// so whether it is really theirs, is not yet known (MP-41 stays open
// until a `DAAL_RACE_SINGMUX=1 go test -race -tags singbox ./engine/`
// run names it). Only tests whose point IS the multiplexed path use
// this skip; the engine's concurrency tests (the side probes) dial a
// plain outbound under -race instead (muxUnlessRace), so they still run
// with the race detector on.
//
// DAAL_RACE_SINGMUX=1 runs them anyway, to find the one that fires and
// report it upstream.
func skipMuxUnderRace(t *testing.T) {
	t.Helper()
	if muxRaceSkipped() {
		t.Skip("dials a multiplexed outbound: the sing-mux race under -race (MP-41); DAAL_RACE_SINGMUX=1 runs it")
	}
}

func muxRaceSkipped() bool {
	return raceEnabled && os.Getenv("DAAL_RACE_SINGMUX") != "1"
}

// muxUnlessRace picks the profile a test that is about the engine, not
// about multiplexing, dials: the multiplexed one normally (the routes a
// relay mints are multiplexed), the plain one under -race, so the test
// still runs with the race detector on while the sing-mux race is open.
func muxUnlessRace(muxed, plain string) string {
	if muxRaceSkipped() {
		return plain
	}
	return muxed
}
