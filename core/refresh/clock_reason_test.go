package refresh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
)

// CLOCK-REASON / SUBKEY-WINDOW-REJECTED. A document signed by a sub-key
// whose certificate is outside its window on the phone's clock is
// refused with its own typed error, kept out of notGenuine, so the walk
// can name the phone's date instead of saying the address was not
// signed. A forgery is still a bad signature, whatever its window.

// clockNow is the fixed phone clock of these tests.
var clockNow = time.Date(2026, 8, 17, 12, 0, 0, 0, time.UTC)

// subkeyDoc is a document for rp-1 signed by a fresh sub-key that the
// root certifies for [from, until).
func subkeyDoc(t *testing.T, rootPub ed25519.PublicKey, rootPriv ed25519.PrivateKey, docTime, from, until time.Time,
	mut func(*FreshnessDocument)) []byte {
	t.Helper()
	subPub, subPriv, _ := ed25519.GenerateKey(rand.Reader)
	doc := baseDoc(rootPub, docTime)
	doc.SubkeyCert = makeSubkeyCert(t, rootPub, rootPriv, subPub, from, until)
	if mut != nil {
		mut(doc)
	}
	return signFreshnessDoc(t, doc, subPriv)
}

func TestSubkeyWindow_IsTypedAndNotNotGenuine(t *testing.T) {
	rootPub, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	verify := func(raw []byte) error {
		_, err := VerifyFreshnessDocument(raw, FreshnessVerifyOpts{PublisherRootPub: rootPub, Now: clockNow})
		return err
	}
	for name, w := range map[string][2]time.Time{
		// The phone's clock is past the certificate (a clock far ahead).
		"after the window": {clockNow.Add(-48 * time.Hour), clockNow.Add(-time.Hour)},
		// The phone's clock is before it (a clock reset to an old date).
		"before the window": {clockNow.Add(time.Hour), clockNow.Add(48 * time.Hour)},
	} {
		err := verify(subkeyDoc(t, rootPub, rootPriv, clockNow, w[0], w[1], nil))
		if !errors.Is(err, ErrFreshnessSubkeyWindow) {
			t.Fatalf("%s: err = %v, want ErrFreshnessSubkeyWindow", name, err)
		}
		if notGenuine(err) || errors.Is(err, ErrFreshnessSignature) {
			t.Fatalf("%s: a genuine document out of its window counts as not genuine: %v", name, err)
		}
		if !phoneClockSuspect(err) || !isVerificationError(err) {
			t.Fatalf("%s: phoneClockSuspect=%t isVerificationError=%t", name, phoneClockSuspect(err), isVerificationError(err))
		}
	}

	// In its window it verifies: the window is the only thing refused.
	if err := verify(subkeyDoc(t, rootPub, rootPriv, clockNow, clockNow.Add(-time.Hour), clockNow.Add(time.Hour), nil)); err != nil {
		t.Fatalf("in its window: %v", err)
	}

	// A document altered after the sub-key signed it, out of window: a
	// bad signature, never the clock.
	raw := subkeyDoc(t, rootPub, rootPriv, clockNow, clockNow.Add(-48*time.Hour), clockNow.Add(-time.Hour), nil)
	tampered := []byte(strings.Replace(string(raw), `"sequence":10`, `"sequence":11`, 1))
	if err := verify(tampered); !errors.Is(err, ErrFreshnessSignature) || errors.Is(err, ErrFreshnessSubkeyWindow) {
		t.Fatalf("a tampered document out of window: %v", err)
	}

	// A certificate the root did not sign, out of window: a bad signature.
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	subPub, subPriv, _ := ed25519.GenerateKey(rand.Reader)
	doc := baseDoc(rootPub, clockNow)
	doc.SubkeyCert = makeSubkeyCert(t, rootPub, otherPriv, subPub, clockNow.Add(-48*time.Hour), clockNow.Add(-time.Hour))
	if err := verify(signFreshnessDoc(t, doc, subPriv)); !errors.Is(err, ErrFreshnessSignature) || phoneClockSuspect(err) {
		t.Fatalf("a forged certificate out of window: %v", err)
	}
}

// The mirror walk with a fixed clock: a sub-key out of window and a
// document dated far ahead answer freshness_clock; nothing is applied
// and the high-water mark does not move.
func TestSubkeyWindow_MirrorWalkAnswersTheClock(t *testing.T) {
	eps := []string{"https://a.example.com/f.json", "https://b.example.com/f.json"}
	cases := map[string]func(pub ed25519.PublicKey, priv ed25519.PrivateKey) []byte{
		"sub-key out of window": func(pub ed25519.PublicKey, priv ed25519.PrivateKey) []byte {
			return subkeyDoc(t, pub, priv, clockNow, clockNow.Add(24*time.Hour), clockNow.Add(400*24*time.Hour), nil)
		},
		"dated ahead": func(pub ed25519.PublicKey, priv ed25519.PrivateKey) []byte {
			d := baseDoc(pub, clockNow.Add(MaxDocumentAhead+24*time.Hour))
			return signFreshnessDoc(t, d, priv)
		},
	}
	for name, mk := range cases {
		r, store, sf, pub, priv := newRelayFixture(t, eps)
		r.Now = func() time.Time { return clockNow }
		r.saveRecord("rp-1", freshnessRecord{V: 1, HighWaterSequence: 9, CurrentBundleSHA256: repeatHex("aa")})
		for _, e := range eps {
			sf.bodies[e] = mk(pub, priv)
		}
		res, err := r.Refresh(context.Background(), "rp-1")
		if err == nil || res.Applied || res.Outcome != OutcomeFreshnessClock {
			t.Fatalf("%s: %+v %v, want %s", name, res, err, OutcomeFreshnessClock)
		}
		if got := outcomeOf(store); got != OutcomeFreshnessClock {
			t.Fatalf("%s: audit row %q", name, got)
		}
		if hw := r.loadRecord("rp-1").HighWaterSequence; hw != 9 {
			t.Fatalf("%s: high-water moved to %d", name, hw)
		}
	}
}

// The ladder walk says the same for a note in the file's own slot
// (REJECTED-SPLIT: the two walks agree).
func TestSubkeyWindow_LadderNoteAnswersTheClock(t *testing.T) {
	for _, kind := range []string{"failure", "on_demand"} {
		r, _, set, now, kit := noMirrorFixture(t)
		r.saveRecord("rp-1", freshnessRecord{V: 1, HighWaterSequence: 9, CurrentBundleSHA256: repeatHex("de")})
		doc := subkeyDoc(t, kit.pub, kit.priv, *now, now.Add(24*time.Hour), now.Add(400*24*time.Hour), func(d *FreshnessDocument) {
			d.Sequence = 11
			d.CurrentBundleSHA256 = repeatHex("ab")
			d.CurrentSignedURL = "https://packs.example.com/current.sbp"
		})
		slot := kit.slot(t, *now)
		set.github.set([]Note{fullNote(t, "github", slot, slot, doc, nil, "")}, nil)
		var res RelayPackResult
		var err error
		if kind == "failure" {
			res, err = r.RefreshFailureTriggered(context.Background(), "rp-1", "net-a")
		} else {
			res, err = r.RefreshOnDemand(context.Background(), "rp-1")
		}
		if res.Outcome != OutcomeFreshnessClock || !errors.Is(err, ErrFreshnessSubkeyWindow) || res.Applied {
			t.Fatalf("%s: %+v %v, want %s", kind, res, err, OutcomeFreshnessClock)
		}
		if hw := r.loadRecord("rp-1").HighWaterSequence; hw != 9 {
			t.Fatalf("%s: high-water moved to %d", kind, hw)
		}
	}
}
