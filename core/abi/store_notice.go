package abi

// storeRecoveredID is the diagnostics' `store_recovered_id`: which reset
// of the route store is pending (routestore RecoveryID), "" when none
// is, or when the marker could not be written (the app then says the
// reset once per run, as before). PH-24a.
func storeRecoveredID(c *Core) string {
	if c == nil || c.store == nil || !c.storeRecovered.Load() {
		return ""
	}
	return c.store.RecoveryID()
}
