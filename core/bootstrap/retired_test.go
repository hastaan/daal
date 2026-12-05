package bootstrap

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/trust"
)

// countingDialer counts every dial a provider asks for. A name is resolved
// only inside a dialer, so zero dials is also zero lookups.
type countingDialer struct{ n *int }

func (d countingDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	*d.n++
	return nil, errors.New("dial refused (test)")
}

// Refresh is retired at the lowest layer (wave 1, LAD-3): with pointer
// sets that verify and name a placeholder host, it asks for no dialer,
// dials nothing, pins no publisher, and answers "retired".
func TestProvider_RefreshIsRetired(t *testing.T) {
	s := openStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	rootPub, rootPriv := makeKeyPair(t)
	pubPub, _ := makeKeyPair(t)
	pubFP := bundle.PublisherFingerprint(pubPub).Hex
	set := func(name string) PointerSet {
		ps := PointerSet{Set: name, IssuedAt: now.Format(time.RFC3339),
			ValidUntil: now.Add(time.Hour).Format(time.RFC3339),
			Pointers:   []Pointer{{URL: "https://bootstrap-" + name + ".daal.example/dir.sbp", ExpectedPublisherFingerprintHex: pubFP}}}
		ps, err := SignPointerSet(ps, rootPriv)
		if err != nil {
			t.Fatal(err)
		}
		return ps
	}
	m := &Manifest{
		ProjectRootPub:    rootPub,
		PublisherRootPubs: map[string]ed25519.PublicKey{pubFP: pubPub},
		PrimaryPointers:   set("primary"),
		FallbackPointers:  set("fallback"),
	}
	dials, asked := 0, 0
	p := NewProvider(s, &trust.StoreAdapter{S: s}, m, func() Dialer {
		asked++
		return countingDialer{n: &dials}
	}, func() time.Time { return now })

	res, err := p.Refresh(context.Background(), time.Second)
	if !errors.Is(err, ErrPointerLayerRetired) || res.Reason != ReasonRetired || res.DirectoryFetched {
		t.Fatalf("Refresh = %+v, %v", res, err)
	}
	if dials != 0 || asked != 0 {
		t.Fatalf("Refresh dialled %d times (%d dialer requests)", dials, asked)
	}
	for _, fp := range []string{pubFP, bundle.PublisherFingerprint(rootPub).Hex} {
		if _, err := s.GetPublisher(fp); err == nil {
			t.Fatal("Refresh pinned a fixture publisher as official")
		}
	}
}
