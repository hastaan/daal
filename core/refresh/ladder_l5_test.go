package refresh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/bootstrap"
)

// L5 of the wave-1 closing round, with E1 and E2 of its review: what a
// walk of a pack with no mirror answers, and what it costs.
//
//   - The ladder was held, allowed, ran and asked somebody, and found no
//     verified document: the common answer (unreachable; rejected for a
//     note that is not the publisher's; cancelled), never no_endpoints,
//     never unchanged.
//   - no_endpoints stays for a pack that may not walk anything: no ladder
//     held, a walk that may not run the ladder, or a ladder that asked
//     nobody.
//   - The person's button with a route up answers tunnel_required (E2).
//   - The engine's walk that ran the ladder and asked nobody keeps its
//     floor stamp (E1).

func ladderCalls(s *ladderSet) int {
	return s.github.Calls() + s.front.Calls() + s.direct.Calls() + s.jsdelivr.Calls() + s.dnsC.Calls()
}

func TestL5_LadderFoundNothingIsUnreachable(t *testing.T) {
	for _, kind := range []string{"failure", "on_demand"} {
		for _, carrierErr := range []error{nil, errors.New("connection reset")} {
			r, _, set, _, _ := noMirrorFixture(t)
			for _, c := range []*FakeCarrier{set.github, set.front, set.direct, set.jsdelivr, set.dnsC} {
				c.set(nil, carrierErr)
			}
			var res RelayPackResult
			var err error
			if kind == "failure" {
				res, err = r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
			} else {
				res, err = r.RefreshOnDemand(context.Background(), "rp-1")
			}
			if res.Outcome != OutcomeFreshnessUnreachable || err == nil || res.EndpointsTried == 0 {
				t.Fatalf("%s, carriers err %v: %+v %v", kind, carrierErr, res, err)
			}
			if set.log.count("mirror") != 0 {
				t.Fatalf("%s: a mirror was fetched: %v", kind, set.log.all())
			}
			if got := r.loadRecord("rp-1").LastOutcome; got != OutcomeFreshnessUnreachable {
				t.Fatalf("%s: last outcome %q", kind, got)
			}
		}
	}
}

// A note in our slot whose document was not signed by this file's
// publisher: rejected. A note the publisher did sign is no rejection,
// even when it names another pack, lives too long or is stale (the
// screen's sentence says "not signed by your sender").
func TestL5_LadderNoteThatFailsVerification(t *testing.T) {
	otherPub, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	newer := func(pub ed25519.PublicKey, priv ed25519.PrivateKey, mut func(*FreshnessDocument)) []byte {
		return servedDoc(t, pub, priv, func(d *FreshnessDocument) {
			d.Sequence = 11
			d.CurrentBundleSHA256 = repeatHex("ab")
			d.CurrentSignedURL = "https://packs.example.com/current.sbp"
			if mut != nil {
				mut(d)
			}
		})
	}
	cases := []struct {
		name string
		doc  func(kit ladderKit) []byte
		want string
	}{
		{"another publisher", func(ladderKit) []byte { return newer(otherPub, otherPriv, nil) }, OutcomeFreshnessRejected},
		{"bad signature", func(k ladderKit) []byte {
			return []byte(strings.Replace(string(newer(k.pub, k.priv, nil)), `"sequence":11`, `"sequence":12`, 1))
		}, OutcomeFreshnessRejected},
		{"another pack", func(k ladderKit) []byte {
			return newer(k.pub, k.priv, func(d *FreshnessDocument) { d.RelayPackID = "rp-other" })
		}, OutcomeFreshnessUnreachable},
		// Signed by the publisher, so not a rejection: a relay that moved
		// and whose new document does not list this pack in supersedes
		// gives another pack (E-R1).
		{"life too long", func(k ladderKit) []byte {
			return newer(k.pub, k.priv, func(d *FreshnessDocument) {
				d.NotAfter = time.Now().Add(NoteDocumentMaxLife + 100*time.Hour).UTC().Format(time.RFC3339)
			})
		}, OutcomeFreshnessUnreachable},
		{"old sequence", func(k ladderKit) []byte {
			return newer(k.pub, k.priv, func(d *FreshnessDocument) { d.Sequence = 5 })
		}, OutcomeFreshnessUnreachable},
		{"expired", func(k ladderKit) []byte {
			return newer(k.pub, k.priv, func(d *FreshnessDocument) {
				d.NotAfter = time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
			})
		}, OutcomeFreshnessUnreachable},
	}
	for _, tc := range cases {
		for _, kind := range []string{"failure", "on_demand"} {
			r, _, set, now, kit := noMirrorFixture(t)
			r.saveRecord("rp-1", freshnessRecord{V: 1, HighWaterSequence: 9, CurrentBundleSHA256: repeatHex("de")})
			slot := kit.slot(t, *now)
			set.github.set([]Note{fullNote(t, "github", slot, slot, tc.doc(kit), nil, "")}, nil)
			var res RelayPackResult
			var err error
			if kind == "failure" {
				res, err = r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
			} else {
				res, err = r.RefreshOnDemand(context.Background(), "rp-1")
			}
			if res.Outcome != tc.want || err == nil || res.Applied || res.ViaLadder {
				t.Errorf("%s, %s: %+v %v, want %s", tc.name, kind, res, err, tc.want)
			}
			if tc.want == OutcomeFreshnessRejected && !isVerificationError(err) {
				t.Errorf("%s, %s: error %v is no verification error", tc.name, kind, err)
			}
			if hw := r.loadRecord("rp-1").HighWaterSequence; hw != 9 {
				t.Errorf("%s, %s: high-water moved to %d", tc.name, kind, hw)
			}
		}
	}
}

// No ladder held: nothing to walk, no_endpoints, nothing dialled, and
// the floors are given back as before.
func TestL5_NoLadderHeldStaysNoEndpoints(t *testing.T) {
	for _, kind := range []string{"failure", "on_demand"} {
		r, store, set, _, _ := noMirrorFixture(t)
		delete(store.secrets, bundle.UpdateCarriersStoreKey("r-1"))
		dialled := false
		r.DirectDialer = DialerFn(func() (bootstrap.Dialer, bool, error) {
			dialled = true
			return NoDialer, false, nil
		})
		var res RelayPackResult
		var err error
		if kind == "failure" {
			res, err = r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		} else {
			res, err = r.RefreshOnDemand(context.Background(), "rp-1")
		}
		if err != nil || res.Outcome != OutcomeFreshnessNoEndpoints || dialled || len(set.log.all()) != 0 {
			t.Fatalf("%s: %+v %v dialled=%v %v", kind, res, err, dialled, set.log.all())
		}
		if kind == "failure" {
			if due, _ := r.FailureTriggeredDue("rp-1", "net-a"); !due {
				t.Fatal("a walk with nothing to walk kept the engine's floor")
			}
		} else if due, _ := r.OnDemandDue("rp-1"); !due {
			t.Fatal("a walk with nothing to walk spent the button's minute")
		}
	}
}

// Walks that may not run the ladder: unchanged, nothing asked, nothing
// dialled.
func TestL5_WalksThatMayNotRunTheLadder(t *testing.T) {
	dialCount := 0
	direct := DialerFn(func() (bootstrap.Dialer, bool, error) {
		dialCount++
		return NoDialer, false, nil
	})

	// The scheduled poll and the user kind of the scheduler's API.
	r, _, set, _, _ := noMirrorFixture(t)
	r.DirectDialer = direct
	if res, err := r.Refresh(context.Background(), "rp-1"); err != nil || res.Outcome != OutcomeFreshnessNoEndpoints || len(set.log.all()) != 0 {
		t.Fatalf("scheduled: %+v %v %v", res, err, set.log.all())
	}
	if res, err := r.RefreshUser(context.Background(), "rp-1"); err != nil || res.Outcome != OutcomeFreshnessNoEndpoints || len(set.log.all()) != 0 {
		t.Fatalf("user: %+v %v %v", res, err, set.log.all())
	}

	// A route is up. The engine's own walk is refused outright (as
	// before). The person's button says tunnel_required (E2): nothing
	// is dialled and the button's minute is not spent.
	SetTunnelRequired(true)
	if res, _ := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a"); res.Outcome != OutcomeFreshnessTunnel {
		t.Fatalf("failure under a route: %+v", res)
	}
	res, err := r.RefreshOnDemand(context.Background(), "rp-1")
	SetTunnelRequired(false)
	if res.Outcome != OutcomeFreshnessTunnel || !errors.Is(err, ErrTunnelRequired) || res.EndpointsTried != 0 {
		t.Fatalf("button under a route: %+v %v", res, err)
	}
	if len(set.log.all()) != 0 || dialCount != 0 {
		t.Fatalf("under a route: asked %v, direct dialers %d", set.log.all(), dialCount)
	}
	if due, _ := r.OnDemandDue("rp-1"); !due {
		t.Fatal("the refused button spent the person's minute")
	}
	if got := r.loadRecord("rp-1").LastOutcome; got != OutcomeFreshnessTunnel {
		t.Fatalf("last outcome %q", got)
	}

	// The same button with no ladder held keeps no_endpoints: that file
	// really has no way to get a new address.
	r2, store2, set2, _, _ := noMirrorFixture(t)
	delete(store2.secrets, bundle.UpdateCarriersStoreKey("r-1"))
	SetTunnelRequired(true)
	res, err = r2.RefreshOnDemand(context.Background(), "rp-1")
	SetTunnelRequired(false)
	if err != nil || res.Outcome != OutcomeFreshnessNoEndpoints || len(set2.log.all()) != 0 {
		t.Fatalf("button under a route, no ladder: %+v %v", res, err)
	}

	// The direct kinds' refresh() itself, with a route up: the failure
	// kind keeps no_endpoints (it never gets here with a route up).
	r3, _, set3, _, _ := noMirrorFixture(t)
	SetTunnelRequired(true)
	res, _ = r3.refresh(context.Background(), "rp-1", kindFailure, "net-a")
	SetTunnelRequired(false)
	if res.Outcome != OutcomeFreshnessNoEndpoints || len(set3.log.all()) != 0 {
		t.Fatalf("failure kind under a route: %+v", res)
	}
}

// The ladder ran but asked nobody: no_endpoints (nothing was asked, so
// "couldn't reach" would be false), and for the engine's walk the floor
// keeps its stamp (E1). Before the fix the stamp was given back and
// FailureTriggeredDue was true again at once.
func TestL5_EngineWalkThatAskedNobodyKeepsTheFloor(t *testing.T) {
	r, _, set, now, _ := noMirrorFixture(t)
	for _, c := range []*FakeCarrier{set.github, set.front, set.direct, set.jsdelivr, set.dnsC} {
		c.set(nil, errors.New("connect timeout"))
	}
	zero := false
	for i := 0; i < 10 && !zero; i++ {
		before := ladderCalls(set)
		res, _ := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if res.Outcome == OutcomeFreshnessRateLimited {
			t.Fatalf("walk %d held by the floor: %+v", i, res)
		}
		if ladderCalls(set) == before {
			zero = true
			if res.Outcome != OutcomeFreshnessNoEndpoints || res.EndpointsTried != 0 || !res.ladderRan {
				t.Fatalf("a walk that asked nobody: %+v", res)
			}
			break
		}
		if res.Outcome != OutcomeFreshnessUnreachable {
			t.Fatalf("walk %d asked somebody: %+v", i, res)
		}
		*now = now.Add(61 * time.Minute)
	}
	if !zero {
		t.Fatal("premise: no walk asked nobody")
	}
	if due, wait := r.FailureTriggeredDue("rp-1", "net-a"); due || wait <= 0 {
		t.Fatalf("after a walk that asked nobody the engine may walk again at once (due=%v wait=%v)", due, wait)
	}
	if res, _ := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a"); res.Outcome != OutcomeFreshnessRateLimited {
		t.Fatalf("the next walk was not held: %+v", res)
	}
}

// E-R2: a walk that asked nobody keeps the floor but is not counted by
// the hour and day ceiling, which limits what leaves the device. A
// phone held by a block for hours must still walk at once on a new
// network. Before the fix the empty walks filled the day's twelve after
// about nine hours and FailureTriggeredDue held every network for 14 h.
func TestL5_WalksThatAskedNobodyDoNotFillTheCeiling(t *testing.T) {
	r, _, set, now, _ := noMirrorFixture(t)
	for _, c := range []*FakeCarrier{set.github, set.front, set.direct, set.jsdelivr, set.dnsC} {
		c.set(nil, errors.New("connect timeout"))
	}
	start := *now
	real, empty := 0, 0
	for now.Sub(start) < 16*time.Hour {
		if due, wait := r.FailureTriggeredDue("rp-1", "net-a"); !due {
			if wait <= 0 {
				t.Fatalf("not due with no wait at %v", now.Sub(start))
			}
			// Whenever net-a waits, a network never walked is due a
			// minute after the last walk.
			held := *now
			*now = now.Add(networkChangeFloor)
			if d, w := r.FailureTriggeredDue("rp-1", "net-b"); !d {
				t.Fatalf("a new network at %v after %d real and %d empty walks: held %v",
					now.Sub(start), real, empty, w)
			}
			*now = held.Add(wait)
			continue
		}
		before := ladderCalls(set)
		res, _ := r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		if res.Outcome == OutcomeFreshnessRateLimited {
			t.Fatalf("due but held at %v: %+v", now.Sub(start), res)
		}
		if ladderCalls(set) == before {
			empty++
			if res.EndpointsTried != 0 || !res.ladderRan {
				t.Fatalf("a walk that asked nobody: %+v", res)
			}
		} else {
			real++
		}
	}
	if empty == 0 || real == 0 {
		t.Fatalf("premise: real=%d empty=%d", real, empty)
	}
	*now = now.Add(2 * time.Minute)
	if due, wait := r.FailureTriggeredDue("rp-1", "net-b"); !due {
		t.Fatalf("a new network after %d real and %d empty walks: held %v", real, empty, wait)
	}
	if got := len(pruneFailureLog(r.loadRecord("rp-1").OnFailureLog, *now)); got != real {
		t.Fatalf("the ceiling counts %d walks, %d went out (empty %d)", got, real, empty)
	}
}

// The drill keeps its answers: a note that fails verification is no
// rejection for it (its per-class words say what each class gave), an
// empty answer is unreachable.
func TestL5_DrillUnchanged(t *testing.T) {
	otherPub, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	r, _, set, now, kit := noMirrorFixture(t)
	slot := kit.slot(t, *now)
	doc := servedDoc(t, otherPub, otherPriv, func(d *FreshnessDocument) { d.Sequence = 11 })
	set.github.set([]Note{fullNote(t, "github", slot, slot, doc, nil, "")}, nil)
	res, _ := r.RefreshDrill(context.Background(), "rp-1")
	if res.Outcome != OutcomeFreshnessUnreachable {
		t.Fatalf("drill with a forged note: %+v", res)
	}
}
