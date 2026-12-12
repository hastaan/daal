package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"daal/core/diagnostics"
)

// The automatic connect's ceiling with the defaults: every ordinary
// attempt, the slow path's long one, and two seconds around them.
func TestAutoCeiling_DefaultIsThirtySeconds(t *testing.T) {
	if got := AutoCeiling(DefaultProofConfig()); got != 30*time.Second {
		t.Fatalf("AutoCeiling(default) = %s, want 30s", got)
	}
	// A zero config is the default, normalised.
	if got := AutoCeiling(ProofConfig{}); got != 30*time.Second {
		t.Fatalf("AutoCeiling(zero) = %s, want 30s", got)
	}
}

// REALITY-45S-TIMEOUT: an attempt that does not end with its context
// cannot hold a candidate past the ceiling. The proof fails as a
// timeout — it is not "cancelled", which only the caller may say.
func TestRunProof_CeilingEndsAnAttemptThatIgnoresItsContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	cfg := cfgFor("a.example:443", "b.example:443")
	cfg.AttemptTimeout = 2 * time.Second
	cfg.Ceiling = 200 * time.Millisecond
	settled := false
	start := time.Now()
	res := runProofWith(context.Background(), cfg, func(int) int { return 0 },
		func(ctx context.Context, host string, port uint16) (diagnostics.Observation, error) {
			select { // deaf to ctx, as a dial queued on a mutex is
			case <-release:
			case <-time.After(2 * time.Second):
			}
			return diagnostics.Observation{}, nil
		},
		proofAids{settle: func(context.Context, *diagnostics.Observation) { settled = true }})
	took := time.Since(start)
	if res.OK || res.Cancelled {
		t.Fatalf("want a failed proof, got %+v", res)
	}
	if took > 400*time.Millisecond {
		t.Fatalf("the proof took %s past a 200ms ceiling", took)
	}
	if !res.Observation.Timeout || !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Fatalf("want a timeout, got err=%v obs=%+v", res.Err, res.Observation)
	}
	if res.Attempts != 1 || len(res.Failed) != 1 {
		t.Fatalf("attempts=%d failed=%d; nothing follows the ceiling", res.Attempts, len(res.Failed))
	}
	if settled {
		t.Fatal("settle ran after the ceiling")
	}
}

// The slow path's long attempt is cut by the ceiling too, and what the
// earlier attempts saw still makes it path_too_slow.
func TestRunProof_CeilingCutsTheSlowAttempt(t *testing.T) {
	cfg := slowCfg("a.example:443", "b.example:443", "c.example:443")
	cfg.Ceiling = 700 * time.Millisecond
	n := 0
	start := time.Now()
	res := runProof(context.Background(), cfg, func(int) int { return 0 },
		func(ctx context.Context, host string, port uint16) (diagnostics.Observation, error) {
			n++
			<-ctx.Done()
			return timeoutObs(diagnostics.PhaseHandshake, true)
		})
	took := time.Since(start)
	if res.OK || res.Cancelled || !res.Extended || n != 3 {
		t.Fatalf("got %+v after %d attempts", res, n)
	}
	if took > 1200*time.Millisecond {
		t.Fatalf("took %s with a 700ms ceiling (the slow budget is 2s)", took)
	}
	if got := res.Category(); got != diagnostics.PathTooSlow {
		t.Fatalf("category = %s, want path_too_slow", got)
	}
}

// The caller's cancel is still a cancel with a ceiling set.
func TestRunProof_CeilingKeepsTheCallersCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cfg := cfgFor("a.example:443", "b.example:443")
	cfg.Ceiling = 5 * time.Second
	res := runProof(ctx, cfg, func(int) int { return 0 },
		func(actx context.Context, host string, port uint16) (diagnostics.Observation, error) {
			cancel()
			<-actx.Done()
			return diagnostics.Observe(actx.Err(), diagnostics.PhaseHandshake, false, true), actx.Err()
		})
	if !res.Cancelled || res.OK {
		t.Fatalf("an abandoned proof must be reported as cancelled, got %+v", res)
	}
}

// A ceiling the proof stays under changes nothing.
func TestRunProof_CeilingNotReachedChangesNothing(t *testing.T) {
	for _, ceiling := range []time.Duration{0, 10 * time.Second} {
		cfg := cfgFor("a.example:443", "b.example:443")
		cfg.Ceiling = ceiling
		n := 0
		res := runProof(context.Background(), cfg, func(int) int { return 0 },
			func(ctx context.Context, host string, port uint16) (diagnostics.Observation, error) {
				n++
				if n == 1 {
					return timeoutObs(diagnostics.PhaseCarry, false)
				}
				return diagnostics.Observation{}, nil
			})
		if !res.OK || res.Attempts != 2 {
			t.Fatalf("ceiling %s: got %+v", ceiling, res)
		}
	}
}
