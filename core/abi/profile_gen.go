package abi

import "sync"

// profileGens tells a failure of the profile a route HAS from a failure
// of one an import has since replaced.
//
// An import does not take Core.mu, and an attempt releases it for its
// connection check (connectRouteLocked), so a new file for a route can
// be saved while a body built from the route's OLD profile is being
// dialled — on Android, a hold retry runs every few seconds. That
// failure lands after routeRefreshed has forgiven the route, and would
// otherwise rest the route with its NEW credentials for as long as the
// old ones' category says (30 minutes for a reset).
//
// Each route has a generation, bumped by routeRefreshed. An attempt
// reads it before it loads the profile and records it once it dials
// (connectRouteLocked, the race); a failure charged to the route while
// the recorded generation is behind the current one is stale
// (routeDownOptsLocked, sideFailed): no cooldown, no family charge. The
// generation is read BEFORE the profile, so an import that lands in
// between makes the attempt stale, never the other way round — at worst
// a failure of the new profile goes uncharged once, and the next
// attempt charges it.
type profileGens struct {
	mu      sync.Mutex
	gen     map[string]uint64
	dialGen map[string]uint64
}

// current is routeID's generation now.
func (p *profileGens) current(routeID string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen[routeID]
}

// dialled records that routeID was dialled with a profile read at
// generation g.
func (p *profileGens) dialled(routeID string, g uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dialGen == nil {
		p.dialGen = map[string]uint64{}
	}
	p.dialGen[routeID] = g
}

// bump: routeID's profile was replaced (routeRefreshed).
func (p *profileGens) bump(routeID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen == nil {
		p.gen = map[string]uint64{}
	}
	p.gen[routeID]++
}

// stale: was the profile routeID was last dialled with replaced since?
// A route never dialled through a recorded attempt is not stale.
func (p *profileGens) stale(routeID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.dialGen[routeID]
	return ok && d != p.gen[routeID]
}
