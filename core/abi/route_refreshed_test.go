package abi

import (
	"context"
	"io"
	"testing"

	"daal/bundle-go/importer"
	"daal/core/diagnostics"
	"daal/core/engine"
)

// Seen on a phone, 2026-12-14: the publisher revoked a person's VLESS
// credentials on the relay and sent a new file (same relay, same route
// id, new credentials). Every route had failed as `unknown` (a refused
// credential on a family that fails by closing: carry + closed), the
// path manager rested each for 5 minutes, and after the new file was
// opened Connect said "all cooling down" and Try again was off for
// 4 … 11 minutes.

// carryClosed: the relay accepted the connection and closed it without a
// word once the request was sent — what a revoked VLESS user sees.
var carryClosed = func() engine.ProofResult {
	return failedProof(io.EOF, diagnostics.PhaseCarry, false, false)
}

var refreshPub = importer.PublisherInput{Fingerprint: "pub-refresh", DisplayName: "P", TrustLevel: "tofu_friend",
	KeyStatus: "active", FirstSeen: "2026-11-01T00", LastSeenBundle: "2026-11-01T00"}

// credRoute is r1 on relay-a.example with credential uuid.
func credRoute(uuid string) importer.RouteInput {
	return importer.RouteInput{
		RouteID: "r1", TransportFamily: "vless-reality", ScarcityClass: "normal", Engine: "sing-box",
		SourceType: "uri", ModesAllowed: []string{"lifeline", "normal"}, ExpiresAt: "2027-01-01T00:00:00Z",
		ImportedAt: "2026-11-01T00", TrustState: "trusted",
		Profile: []byte(`{"type":"vless","server":"relay-a.example","server_port":443,"uuid":"` + uuid +
			`","tls":{"enabled":true,"server_name":"cover.example"}}`),
	}
}

func importCred(t *testing.T, c *Core, uuid string) {
	t.Helper()
	if err := c.adapter.SaveImport(refreshPub, []importer.RouteInput{credRoute(uuid)}); err != nil {
		t.Fatal(err)
	}
}

// An `unknown` failure is recorded — the durable row, this network's
// memory — and refuses nothing: the next connect tries the route.
func TestUnknownFailure_DoesNotBlockTheNextConnect(t *testing.T) {
	rig := newAutoRig(t, nil)
	importCred(t, rig.c, "u-1")
	rig.fail("r1", carryClosed())
	res := rig.connectAuto()
	if res.Connected || len(res.Tried) != 1 || res.Tried[0].Category != string(diagnostics.Unknown) {
		t.Fatalf("premise: a revoked credential fails as unknown: %+v", res)
	}
	if ok, why := rig.c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("an unknown failure rested the route: %s", why)
	}
	row, _ := rig.c.store.GetRoute("r1")
	if row.ConsecutiveFailures != 1 || row.LastFailureCategory != string(diagnostics.Unknown) {
		t.Fatalf("the failure was not recorded: %+v", row)
	}
	if _, ok := rig.c.routeMemory()["r1"]; !ok {
		t.Fatal("this network does not remember the failure")
	}
	again := rig.connectAuto()
	if again.Verdict == AutoVerdictAllCoolingDown || again.Candidates != 1 || len(again.Tried) != 1 ||
		again.Tried[0].Result != AutoResultNotCarrying {
		t.Fatalf("second press did not try the route: %+v", again)
	}
	// And a pick by hand is not refused either.
	rig.carry("r1")
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("a pick by hand was refused: %v", err)
	}
}

// A censorship-class failure still rests the route; the same file opened
// again does not lift that. A file with NEW credentials for the same
// server does: the failure was the old credentials'. The route's history
// stays (same server).
func TestRouteRefreshed_NewCredentialsForgiveTheRouteAndTheNextConnectTriesIt(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	importCred(t, c, "u-1")
	rig.fail("r1", answeredReset())
	if res := rig.connectAuto(); res.Connected || res.Tried[0].Category != string(diagnostics.TCPReset) {
		t.Fatalf("premise: %+v", res)
	}
	if ok, _ := c.pm.CanAttempt("r1", "vless-reality"); ok {
		t.Fatal("a tcp_reset did not rest the route")
	}
	if res := rig.connectAuto(); res.Verdict != AutoVerdictAllCoolingDown {
		t.Fatalf("premise: second press %+v", res)
	}

	// The same credentials again: nothing is forgiven.
	importCred(t, c, "u-1")
	if ok, _ := c.pm.CanAttempt("r1", "vless-reality"); ok {
		t.Fatal("the same file opened again lifted a censorship-class cooldown")
	}
	if a := autoBlock(t); a["state"] != AutoStateFailed || a["verdict"] != AutoVerdictAllCoolingDown {
		t.Fatalf("the verdict went away on the same file: %v", a)
	}

	lc := captureLog(t)
	importCred(t, c, "u-2")
	if ok, why := c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("new credentials left the route resting: %s", why)
	}
	if !lc.has("route refreshed route=r1 reason=new_profile") {
		t.Fatalf("log: %v", lc.all())
	}
	blob := diagBlob(t)
	if a, _ := blob["auto"].(map[string]any); a["state"] == AutoStateFailed {
		t.Fatalf("the old credentials' verdict is still on show: %v", a)
	}
	if blob["route_check"] != RouteCheckNone {
		t.Fatalf("the old credentials' failed connect is still on show: %v", blob["route_check"])
	}
	row, _ := c.store.GetRoute("r1")
	if row.ConsecutiveFailures == 0 || row.LastFailureBucket == "" {
		t.Fatalf("the same server's history was reset: %+v", row)
	}
	// The stored cooldown was the old credentials' too: after a restart
	// the summaries read it, and would say the route rests.
	if row.CooldownUntil != "" {
		t.Fatalf("the row still says the route rests until %s", row.CooldownUntil)
	}
	if _, ok := c.routeMemory()["r1"]; !ok {
		t.Fatal("this network forgot the same server")
	}

	rig.carry("r1")
	res := rig.connectAuto()
	if !res.Connected || res.RouteID != "r1" {
		t.Fatalf("the next connect did not try the new credentials: %+v", res)
	}
}

// A family cooldown the route's own failure started goes with it.
func TestRouteRefreshed_TakesBackTheFamilyChargeOfTheRoute(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	importCred(t, c, "u-1")
	c.pm.Attempt("r1", "vless-reality")
	c.pm.Failed("r1", "vless-reality", diagnostics.TLSSNIOrCertBlockSuspected)
	if ok, _ := c.pm.CanAttempt("r9", "vless-reality"); ok {
		t.Fatal("premise: the family is not resting")
	}
	importCred(t, c, "u-2")
	if ok, why := c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("the route is still resting: %s", why)
	}
	if ok, why := c.pm.CanAttempt("r9", "vless-reality"); !ok {
		t.Fatalf("the family is still resting: %s", why)
	}
}

// A family step another route earned is not the refreshed route's to
// take back.
func TestRouteRefreshed_LeavesAFamilyStepAnotherRouteEarned(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	importCred(t, c, "u-1")
	c.pm.Attempt("r1", "vless-reality")
	c.pm.Failed("r1", "vless-reality", diagnostics.TLSSNIOrCertBlockSuspected)
	c.pm.Attempt("r2", "vless-reality")
	c.pm.Failed("r2", "vless-reality", diagnostics.TLSSNIOrCertBlockSuspected)
	lc := captureLog(t)
	importCred(t, c, "u-2")
	if ok, _ := c.pm.CanAttempt("r9", "vless-reality"); ok {
		t.Fatal("r1's new credentials lifted the family step r2 earned")
	}
	if !lc.has("route refreshed route=r1 reason=new_profile family_forgiven=false") {
		t.Fatalf("log: %v", lc.all())
	}
}

// Review finding (2026-12-14): a new file opened WHILE an attempt dials
// the old profile (Android's hold retry runs every few seconds). The old
// profile's failure lands after the refresh forgave the route; it must
// not rest the route with its new credentials. The next failure — of
// the new profile — is charged as ever.
func TestRouteRefreshed_AFailureOfTheOldProfileMidAttemptChargesNothing(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	importCred(t, c, "u-1")
	rig.set("r1", func(context.Context) engine.ProofResult {
		importCred(t, c, "u-2")
		return answeredReset()
	})
	lc := captureLog(t)
	res := rig.connectAuto()
	if res.Connected || len(res.Tried) != 1 || res.Tried[0].Category != string(diagnostics.TCPReset) {
		t.Fatalf("premise: the old profile fails with a reset: %+v", res)
	}
	if !lc.has("stale_profile=true") {
		t.Fatalf("log: %v", lc.all())
	}
	if ok, why := c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("the old profile's reset rested the new one: %s", why)
	}
	if row, _ := c.store.GetRoute("r1"); row.CooldownUntil != "" {
		t.Fatalf("the row says the route rests until %s", row.CooldownUntil)
	}

	// The new profile fails the same way: now it is charged.
	rig.fail("r1", answeredReset())
	if again := rig.connectAuto(); again.Connected || len(again.Tried) != 1 {
		t.Fatalf("the next connect did not try the new profile: %+v", again)
	}
	if ok, _ := c.pm.CanAttempt("r1", "vless-reality"); ok {
		t.Fatal("a reset of the new profile rested nothing")
	}
}

// The same with a pick by hand (SetRoute), whose failure is not a
// candidate's.
func TestRouteRefreshed_AFailureOfTheOldProfileOfAPickChargesNothing(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	importCred(t, c, "u-1")
	rig.set("r1", func(context.Context) engine.ProofResult {
		importCred(t, c, "u-2")
		return answeredReset()
	})
	_ = SetRoute("r1")
	if ok, why := c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("the old profile's reset rested the new one: %s", why)
	}
	if blob := diagBlob(t); blob["route_check"] != RouteCheckNone {
		t.Fatalf("the old profile's failed connect is still on show: %v", blob["route_check"])
	}
}

// engine_apply_cooldown (the desktop's "rest this route") still rests
// the route although `unknown` failures no longer do.
func TestApplyCooldown_StillRestsTheRoute(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes[:1])
	if err := ApplyCooldown("r1", 60); err != nil {
		t.Fatal(err)
	}
	if ok, _ := rig.c.pm.CanAttempt("r1", "vless-reality"); ok {
		t.Fatal("apply_cooldown did not rest the route")
	}
	if res := rig.connectAuto(); res.Verdict != AutoVerdictAllCoolingDown || res.Candidates != 0 {
		t.Fatalf("got %+v", res)
	}
}

// The bug's own shape: the old credentials failed as `unknown` (no
// cooldown, so their failed connect would otherwise stay on show until
// the next connect). New credentials end it at the next read.
func TestRouteRefreshed_EndsTheFailedConnectOfAnUnknownFailure(t *testing.T) {
	rig := newAutoRig(t, nil)
	importCred(t, rig.c, "u-1")
	rig.fail("r1", carryClosed())
	if res := rig.connectAuto(); res.Connected {
		t.Fatalf("premise: %+v", res)
	}
	importCred(t, rig.c, "u-1")
	if blob := diagBlob(t); blob["route_check"] != RouteCheckFailed {
		t.Fatalf("premise: the same file ended the failed connect: %v", blob["route_check"])
	}
	importCred(t, rig.c, "u-2")
	blob := diagBlob(t)
	if blob["route_check"] != RouteCheckNone {
		t.Fatalf("the old credentials' failed connect is still on show: %v", blob["route_check"])
	}
	if a, _ := blob["auto"].(map[string]any); a["state"] == AutoStateFailed {
		t.Fatalf("the old credentials' verdict is still on show: %v", a)
	}
}
