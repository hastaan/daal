package trust

import (
	"errors"
	"strings"
	"sync"

	"daal/core/routestore"
)

// FixturePublisherIDs are the fingerprints of the three keys an older
// build pinned at trust "official" from the embedded bootstrap fixtures
// (core/bootstrap/embedded/fixtures: the project root and the two
// fixture publishers), through engine_bootstrap_install_seeds. That call
// pins nothing now (ABI 72), but the rows, and any seed routes imported
// under them, stay on a phone that ran an older build (LOOKUP-3). The
// keys are test fixtures from the repository: nothing they sign may be
// trusted, at any level. TestFixturePublishers_MatchTheEmbeddedKeys
// holds this list to the embedded keys.
var FixturePublisherIDs = []string{
	"0db8eb229afb68b36d182e0f4adb494899454f611edaa0ad7771698f8dadd2c9", // project-root.pub
	"488c160475debbfa08ef2f0adff05376ffdf57238a88d2629a2a990afeed60d7", // publisher-0.pub (daal-bootstrap-0)
	"eb9371ec5c210d3281bfd0e12057e222864f38313bed7c818d3ff7b2ef0e2f8c", // publisher-1.pub (daal-bootstrap-1)
}

// DropFixturePublishers removes every fixture publisher the store still
// holds (FixturePublisherIDs), with its trust audit rows and its routes,
// as the person's "remove" would (routestore DeletePublisher). Returns
// how many publishers it removed and how many routes went with them.
// Idempotent: a store without them is left as it is, so it may run at
// every start.
func DropFixturePublishers(s *routestore.Store) (publishers, routes int, err error) {
	if s == nil {
		return 0, 0, errors.New("trust: nil store")
	}
	for _, fp := range FixturePublisherIDs {
		row, gerr := s.GetPublisher(fp)
		if gerr != nil || !strings.EqualFold(row.PublisherID, fp) {
			// Not held (a lookup error is read as not held: this repair
			// must never stop the engine from starting).
			continue
		}
		if row.Removed() {
			// Already only a placeholder another publisher's rows name.
			continue
		}
		n, derr := s.DeletePublisher(row.PublisherID)
		if derr != nil {
			err = errors.Join(err, derr)
			continue
		}
		publishers++
		routes += n
	}
	return publishers, routes, err
}

// fixtureDrop runs DropFixturePublishers once per adapter.
type fixtureDrop struct {
	once sync.Once
}

// EnsureFixturePublishersDropped runs DropFixturePublishers on a's store
// once per adapter (LOOKUP-3). Called from EnsureOwnerRepair, which the
// engine runs at every start and before every save: a phone that ran an
// older build loses the fixture pins at its first start with this one.
// A failure is left for the next start; it never stops a save.
func (a *StoreAdapter) EnsureFixturePublishersDropped() {
	if a == nil || a.S == nil {
		return
	}
	a.fixtures.once.Do(func() {
		_, _, _ = DropFixturePublishers(a.S)
	})
}
