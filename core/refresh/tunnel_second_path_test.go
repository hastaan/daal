package refresh

import (
	"context"
	"errors"
	"testing"

	"daal/core/bootstrap"
	"daal/bundle-go/bundle"
)

// E2-SECOND-PATH. The person's button for a file with no mirror (the
// ladder is its whole walk) has two tunnel_required answers. The first,
// a route already up when the walk starts, is tested in
// TestL5_WalksThatMayNotRunTheLadder. The second runs only when a route
// comes up after that check and before dialFor: dialFor then hands the
// tunnel's dialer (viaTunnel) or refuses (ErrTunnelRequired), and the
// ladder, which never rides a tunnel, may not run.

// routeComesUpStore brings a route up at the first read of the pack's
// freshness record after the ladder's secrets were read: inside
// refresh(), between its RouteActive check and dialFor.
type routeComesUpStore struct {
	*fakeRelayStore
	armed, up bool
}

func (s *routeComesUpStore) GetSecret(key string) ([]byte, error) {
	if key == bundle.UpdateCarriersStoreKey("r-1") {
		s.armed = true
	}
	if s.armed && !s.up && key == freshnessKey("rp-1") {
		s.up = true
		SetTunnelRequired(true)
	}
	return s.fakeRelayStore.GetSecret(key)
}

func TestE2_RouteUpBetweenTheCheckAndTheDialIsTunnelRequired(t *testing.T) {
	for _, via := range []string{"the tunnel's dialer", "a refused dial"} {
		r, store, set, _, _ := noMirrorFixture(t)
		direct := 0
		r.DirectDialer = DialerFn(func() (bootstrap.Dialer, bool, error) {
			direct++
			return NoDialer, false, nil
		})
		if via == "a refused dial" {
			// No tunnel dialer: dial() falls back to directFallback,
			// which refuses while a route is up.
			r.Dialer = nil
		}
		wrapped := &routeComesUpStore{fakeRelayStore: store}
		r.Store = wrapped

		res, err := r.RefreshOnDemand(context.Background(), "rp-1")
		SetTunnelRequired(false)
		if !wrapped.up {
			t.Fatalf("%s: the route never came up; the test did not reach the second path", via)
		}
		if res.Outcome != OutcomeFreshnessTunnel || !errors.Is(err, ErrTunnelRequired) {
			t.Fatalf("%s: %+v %v, want %s", via, res, err, OutcomeFreshnessTunnel)
		}
		if res.EndpointsTried != 0 || res.ViaLadder || res.Applied || len(set.log.all()) != 0 || direct != 0 {
			t.Fatalf("%s: something was asked: %+v asked=%v direct=%d", via, res, set.log.all(), direct)
		}
		if due, _ := r.OnDemandDue("rp-1"); !due {
			t.Fatalf("%s: the refused button spent the person's minute", via)
		}
		if got := r.loadRecord("rp-1").LastOutcome; got != OutcomeFreshnessTunnel {
			t.Fatalf("%s: last outcome %q", via, got)
		}
	}
}
