package engine

import (
	"os"
	"testing"
)

// skipMuxUnderRace skips a test that dials a multiplexed (h2mux)
// outbound when it runs under the race detector (backlog MP-41,
// RACE-SINGMUX). Under `-race -tags singbox` a data race inside the
// upstream sing-mux library fires; it is theirs, not the engine's. The
// sing-mux code runs only where a multiplexed outbound is dialled, so
// these tests are the only ones it can fire in, and every other engine
// test still runs under the race detector with sing-box linked
// (`./daal race`).
//
// DAAL_RACE_SINGMUX=1 runs them anyway, to find the one that fires and
// report it upstream.
func skipMuxUnderRace(t *testing.T) {
	t.Helper()
	if raceEnabled && os.Getenv("DAAL_RACE_SINGMUX") != "1" {
		t.Skip("dials a multiplexed outbound: the upstream sing-mux race (MP-41); DAAL_RACE_SINGMUX=1 runs it")
	}
}
