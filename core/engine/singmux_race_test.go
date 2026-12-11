package engine

import (
	"os"
	"testing"
)

// skipMuxUnderRace skips a test whose relay answers a multiplexed
// (h2mux) outbound when it runs under the race detector (backlog MP-41,
// RACE-SINGMUX). The race is upstream, in sing-mux v0.3.4
// h2mux_conn.go: httpConn.Read checks c.reader (line 45) with no lock
// while the stream's RoundTrip goroutine (h2mux.go:219-228) writes it
// in setup (line 39). It needs a stream that was opened on a session
// that came up, so only a test whose relay answers can trip it. A
// DAAL_RACE_SINGMUX=1 run names three, all in
// proof_midsession_singbox_test.go:
//   - TestProveSubject_MidSessionBlockIsClassifiedLikeAFailedConnect
//   - TestProveSubject_RelayThatReachesNothingIsRelayNoEgress
//   - TestProveSubject_CarryTimeoutMakesNoBareConnectToTheRelay
//
// They fire about one run in two; only they skip. The multiplexed
// tests against a silent relay or address open no session, so they
// never make an httpConn, and run under -race. The engine's
// concurrency tests (the side probes) dial a plain outbound under -race
// instead (muxUnlessRace), so they still run with the race detector on.
//
// DAAL_RACE_SINGMUX=1 runs them anyway (for the upstream report).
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
