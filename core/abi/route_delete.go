package abi

import (
	"errors"
	"fmt"

	"daal/core/engine"
)

// RouteDelete is engine_route_delete: hard-remove a single imported route
// (and its per-route secrets) from the device store. Distinct from a
// revoke — the route vanishes entirely. Callers should disconnect first if
// the route is active; deleting a stored route does not tear down a live
// tunnel by itself.
func RouteDelete(routeID string) error {
	if loadedCore() == nil {
		return errors.New("abi: not initialized")
	}
	if err := loadedCore().store.DeleteRoute(routeID); err != nil {
		return err
	}
	// The per-network memory of the route goes with it (best effort).
	if st := netmemStore(); st != nil {
		_ = st.ForgetRoute(routeID)
	}
	return nil
}

// PublisherDelete is engine_publisher_delete: hard-remove a publisher —
// its pin and its imported routes — except another relay's quarantined
// rows set aside under its id, which stay as that relay's card
// (routestore DeletePublisher). Returns the number of routes removed.
func PublisherDelete(publisherID string) (int, error) {
	if loadedCore() == nil {
		return 0, errors.New("abi: not initialized")
	}
	c := loadedCore()
	var ids []string
	if rows, err := c.store.ListRoutes(); err == nil {
		for _, r := range rows {
			if r.PublisherID == publisherID {
				ids = append(ids, r.RouteID)
			}
		}
	}
	n, err := c.store.DeletePublisher(publisherID)
	if err == nil {
		if st := netmemStore(); st != nil {
			for _, id := range ids {
				if kept, _ := c.store.RouteExists(id); !kept {
					_ = st.ForgetRoute(id)
				}
			}
		}
	}
	return n, err
}

// routesRemoved is core/trust StoreAdapter.OnRoutesRemoved: an import
// has removed rows that the file it saved supersedes (quarantined ones,
// and copies an old build saved under another relay's id: core/trust
// removeSuperseded). What the engine keeps beside them goes too.
// Takes no Core lock — an import may run under it.
func (c *Core) routesRemoved(routeIDs []string) {
	st := netmemStore()
	for _, id := range routeIDs {
		if st != nil {
			_ = st.ForgetRoute(id)
		}
		c.pm.Forgive(id)
	}
	engine.LogInfo(fmt.Sprintf("route owners: removed=%d replaced", len(routeIDs)))
}

// routeRebound is core/trust StoreAdapter.OnRouteRebound: an import has
// saved a route whose id now names another server (a new relay under a
// reused id, a new address, a new relay key — core/trust
// route_identity.go) and has reset the route row's history. What the
// engine keeps beside the row goes too: every network's memory of the
// route and its variants (the grade, the setup time, the order of the
// next connect), and the path manager's cooldown. Takes no Core lock —
// an import may run under it.
func (c *Core) routeRebound(routeID string) {
	if st := netmemStore(); st != nil {
		_ = st.ForgetRoute(routeID)
	}
	c.pm.Forgive(routeID)
	engine.LogInfo(fmt.Sprintf("route history reset route=%s reason=another_server", engine.LogID(routeID)))
}

// routeRefreshed is core/trust StoreAdapter.OnRouteRefreshed: an import
// has saved a route this device already held, on the SAME server, with a
// different profile — new credentials, most often: the publisher revoked
// the old ones on the relay and sent a new file (seen on a phone,
// 2026-12-14: every route then failed, and the person who opened the
// new file was told to wait minutes before Try again would work).
//
// The route's history is about the same server and stays (its grade,
// this network's memory, its failure row). What the engine charged the
// OLD profile with goes, as for the routes of a pack the walk for a new
// address applied (relaypack_recover.go): the route's cooldown (in
// memory and on its row), the family cooldown its own failure set on
// this network if that is still the family's latest step (connect_pinned.go
// takes one back the same way), and the verdict a failed connect left
// on show — so the next connect tries the new profile at once. An
// attempt already dialling the old profile is charged nothing when it
// fails (profile_gen.go).
//
// Takes no Core lock — an import may run under it. The failed connect's
// own record (route_check "failed") is not cleared here: it is marked so
// that the next read clears it (expireFailedConnect), which holds the
// Core lock while it does.
func (c *Core) routeRefreshed(routeID, family string) {
	c.profiles.bump(routeID)
	c.pm.Forgive(routeID)
	familyForgiven := c.pm.ForgiveFamilyChargedBy(routeID, family)
	if c.store != nil {
		_ = c.store.ClearCooldown(routeID)
	}
	c.check.mu.Lock()
	if c.check.state == RouteCheckFailed && !c.check.running && c.check.failedRoute == routeID {
		// Ends at the next read once the route may be tried (a
		// failure that started no cooldown otherwise stays until the
		// next connect: nothing about it changes with time — but a new
		// profile is a change).
		c.check.failedCooled = true
	}
	if c.check.refused == ConnectRefusedCooldown && c.check.refusedRoute == routeID {
		// "That route is resting" is no longer true.
		c.check.refused, c.check.refusedRoute = "", ""
	}
	c.check.mu.Unlock()
	// The automatic connect's verdict ("all cooling down", "all
	// failed") was about the old profile.
	c.auto.expireFailed()
	engine.LogInfo(fmt.Sprintf("route refreshed route=%s reason=new_profile family_forgiven=%t",
		engine.LogID(routeID), familyForgiven))
}
