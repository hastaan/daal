# FILE-LIFE: what a stored route does on day 31, 45 and 181

Lane 1C, wave 1, 2026-12-04. Read from the code at the working tree of
`finish-w1` (HEAD eed452e plus this wave's changes). Pinned by
`core/abi/stored_route_life_test.go` (TestStoredRouteConnectsAfterItsDates).

The case: a person imports a file on day 0. The pack was signed with
`--expiry-days 30`, so the bundle's `expires_at`, every route's
`valid_until` and the mirror set bound into it all end on day 30.

## Short answer

On day 31, 45 and 181 every stored route still connects, exactly as on
day 1. No date makes a stored route stop. What changes after day 30 is
only where the phone looks for news: the mirror set that came inside the
file is no longer asked. The ladder (notes) and the mirrors learned from a
verified document are still asked, with no end date of their own.

## Evidence

1. Nothing sets trust state "expired".
   - The value exists: `core/trust/pin.go:23` (StateExpired) and
     `bundle/go/bundle/types.go:17` (TrustExpired).
   - The importer maps a publisher's level to a trust state in
     `bundle/go/importer/util.go:43-54` (trustStateFromLevel). It returns
     trusted, tofu, revoked or unknown. Never "expired".
   - No other writer exists (grep for "expired" over core/ and
     bundle/go/: only readers and the constants).

2. The connect check refuses by state, never by date.
   - `core/abi/route_check.go:270-275`: "revoked" and "expired" are
     refused. Since nothing writes "expired" (point 1), this branch never
     fires on a date. The check does not read `expires_at`.
   - `core/trust/state.go:101`: the merge on re-import skips a revoked or
     expired row. Same reason, no date.

3. A route's `expires_at` is read in two places only.
   - `core/abi/share.go:150`: as the `valid_until` of a file the person
     shares onward.
   - `core/bootstrap/bootstrap.go:294`: in the status of the retired
     pointer layer, for display.
   Neither refuses a route.

4. Dates are checked when a file arrives, not when a stored route is used.
   - Import: `bundle/go/importer/importer.go:260` and `:354` call
     `bundle.VerifyBundle`, which refuses a bundle past `expires_at`
     (`bundle/go/bundle/sbp.go:336`) and a route past `valid_until`
     (`bundle/go/bundle/sbp.go:450`), against the real clock.
   - Apply of a refresh: `bundle/go/importer/refresh_apply.go:86`, the
     same check on the new pack. A newer pack carries its own new dates.
   So a file that is already past its end cannot be imported again, but
   the routes it put on the phone on day 0 stay.

5. The mirror set inside the file ends with the file.
   - The publisher binds the set with not_after equal to the bundle's
     `expires_at` (`publisher/deploy/freshness/mirrors.go:525-526`).
   - The phone reads it through `importedMirrors`
     (`core/refresh/relaypack_refresh.go:560`), which calls
     `VerifyMirrorDocument` (`core/refresh/relaypack.go:625-626`): past
     not_after plus 10 minutes, the set is refused and dropped.
   - What is still asked (`endpointsFor`,
     `core/refresh/relaypack_refresh.go:521`): the manifest's scalar
     address, which has no date check, and `rec.Mirrors`, the set from a
     verified freshness document, which has no end date of its own.
   - The ladder (git tag and DNS notes) uses the held update secret and
     the week number. No file date gates it.

## Day by day

- Day 31: every route connects. The bound mirror set is dropped. The walk
  asks the scalar address, any mirrors a verified document gave, and the
  ladder.
- Day 45: the same as day 31. Nothing new ends between day 31 and 45.
- Day 181: the same. There is no second date in the file.

If a refresh succeeds at any point, the new pack is applied with its own
dates and the routes are replaced by its routes. If none ever succeeds,
the day-0 routes stay and connect for as long as the relay answers.

## What the test pins

`TestStoredRouteConnectsAfterItsDates` imports the fixture, sets every
route's `expires_at` to day 30, moves the engine clock to day 31, 45 and
181, and asks `RouteConnectPrecheck` for every route: none is refused and
none is in state "expired". At day 3700 (past the fixture pack's own end
and its bound mirror set) the routes still connect and the walk's
endpoint list holds only the scalar address, so the expired set is
really dropped.

Limit: the importer checks a pack against the real clock, so the test
imports a long-lived pack today and moves the engine clock afterwards.
It does not import "on day 0" with a fixed date.
