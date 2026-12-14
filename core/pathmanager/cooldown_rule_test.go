package pathmanager

import (
	"testing"
	"time"

	"daal/core/diagnostics"
)

// allCategories is every category of the taxonomy (core/diagnostics).
var allCategories = []diagnostics.Category{
	diagnostics.AuthFailed, diagnostics.BundleCorrupted, diagnostics.BundleSignatureInvalid,
	diagnostics.DNSBogon, diagnostics.DNSPoisoned, diagnostics.DNSTimeout, diagnostics.EngineCrash,
	diagnostics.NetworkOffline, diagnostics.OriginUnhealthy, diagnostics.PathTooSlow,
	diagnostics.PublisherKeyChanged, diagnostics.PublisherRevoked, diagnostics.QUICCollapsed,
	diagnostics.QUICUnavailable, diagnostics.RelayNoEgress, diagnostics.RouteExpired, diagnostics.SNIRst,
	diagnostics.SubscriptionUnreachable, diagnostics.TCPConnectTimeout, diagnostics.TCPReset,
	diagnostics.TLSHandshakeFailed, diagnostics.TLSSNIOrCertBlockSuspected, diagnostics.UDPAddressBlocked,
	diagnostics.UDPCollapsed, diagnostics.UDPNoReply, diagnostics.UDPPortBlocked, diagnostics.UDPUnavailable,
	diagnostics.Unknown,
}

// ONE rule decides whether a failure cools its route down: the
// taxonomy's (diagnostics.IsCensorshipClass). The path manager kept a
// list of its own, and `unknown` drifted out of it: a revoked credential
// (carry + closed: unknown) rested every route for 5 minutes right after
// the person opened the new file their helper sent.
//
// The categories that rest nothing are written out here, not read from
// IsCensorshipClass: Failed calls that function, so comparing the two
// could not catch a category put on the wrong side of the rule.
var restsNothing = map[diagnostics.Category]bool{
	diagnostics.AuthFailed: true, diagnostics.RouteExpired: true, diagnostics.PublisherRevoked: true,
	diagnostics.PublisherKeyChanged: true, diagnostics.BundleSignatureInvalid: true,
	diagnostics.BundleCorrupted: true, diagnostics.NetworkOffline: true, diagnostics.PathTooSlow: true,
	diagnostics.RelayNoEgress: true, diagnostics.Unknown: true, diagnostics.OriginUnhealthy: true,
}

func TestFailed_CoolsDownExactlyTheCensorshipClasses(t *testing.T) {
	for _, cat := range allCategories {
		m := New()
		m.Attempt("r1", "vless-reality")
		m.Failed("r1", "vless-reality", cat)
		ok, _ := m.CanAttempt("r1", "vless-reality")
		if want := restsNothing[cat]; ok != want {
			t.Errorf("%s: may be tried at once = %t, want %t", cat, ok, want)
		}
		if diagnostics.IsCensorshipClass(cat) == restsNothing[cat] {
			t.Errorf("%s: IsCensorshipClass %t disagrees with the list here", cat, diagnostics.IsCensorshipClass(cat))
		}
	}
}

// A failure of a profile the route no longer has charges nothing, even
// a censorship-class one: no route cooldown, no family step.
func TestFailedUncharged_RestsNothing(t *testing.T) {
	m := New()
	m.Attempt("r1", "vless-reality")
	m.FailedUncharged("r1", diagnostics.TLSSNIOrCertBlockSuspected)
	if ok, why := m.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("the route rests: %s", why)
	}
	if ok, why := m.CanAttempt("r2", "vless-reality"); !ok {
		t.Fatalf("the family rests: %s", why)
	}
	if hs := m.RouteHealth(); len(hs) != 1 || hs[0].CooldownReason != diagnostics.TLSSNIOrCertBlockSuspected {
		t.Fatalf("the reason was not kept: %+v", hs)
	}
}

// ForgiveFamilyChargedBy takes back only the step the route itself set,
// on the network it set it on, while it runs.
func TestForgiveFamilyChargedBy_OnlyTheRoutesOwnStep(t *testing.T) {
	sni := diagnostics.TLSSNIOrCertBlockSuspected
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	fresh := func() *Manager {
		m := New()
		m.SetNow(func() time.Time { return now })
		m.SetActiveNetwork("net-a")
		return m
	}

	// Its own step: forgiven.
	m := fresh()
	m.Failed("r1", "vless-reality", sni)
	if !m.ForgiveFamilyChargedBy("r1", "vless-reality") {
		t.Fatal("the route's own step was not forgiven")
	}
	if ok, why := m.CanAttempt("r9", "vless-reality"); !ok {
		t.Fatalf("the family still rests: %s", why)
	}

	// Another route set the latest step: kept.
	m = fresh()
	m.Failed("r1", "vless-reality", sni)
	m.Failed("r2", "vless-reality", sni)
	if m.ForgiveFamilyChargedBy("r1", "vless-reality") {
		t.Fatal("r1 took back the step r2 earned")
	}
	if ok, _ := m.CanAttempt("r9", "vless-reality"); ok {
		t.Fatal("the family stopped resting")
	}

	// Set on another network: kept (the active network's is r2's).
	m = fresh()
	m.Failed("r1", "vless-reality", sni)
	m.SetActiveNetwork("net-b")
	m.Failed("r2", "vless-reality", sni)
	if m.ForgiveFamilyChargedBy("r1", "vless-reality") {
		t.Fatal("r1's step on net-a lifted net-b's")
	}
	if ok, _ := m.CanAttempt("r9", "vless-reality"); ok {
		t.Fatal("net-b's family cooldown was lifted")
	}

	// Three per-route failures trip the family: nobody's own step.
	m = fresh()
	for _, r := range []string{"r1", "r2", "r1"} {
		m.Failed(r, "vless-reality", diagnostics.TCPReset)
	}
	if ok, _ := m.CanAttempt("r9", "vless-reality"); ok {
		t.Fatal("premise: three resets did not trip the family")
	}
	if m.ForgiveFamilyChargedBy("r1", "vless-reality") {
		t.Fatal("a three-failure trip was taken back by one route")
	}

	// Run out: nothing to forgive.
	m = fresh()
	m.Failed("r1", "vless-reality", sni)
	m.SetNow(func() time.Time { return now.Add(48 * time.Hour) })
	if m.ForgiveFamilyChargedBy("r1", "vless-reality") {
		t.Fatal("a family cooldown that ran out was forgiven")
	}
}

func TestFailed_UnknownLeavesTheReasonButNoCooldown(t *testing.T) {
	m := New()
	for i := 0; i < 5; i++ {
		m.Attempt("r1", "vless-reality")
		m.Failed("r1", "vless-reality", diagnostics.Unknown)
	}
	if ok, why := m.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("unknown cooled the route down: %s", why)
	}
	if ok, why := m.CanAttempt("r2", "vless-reality"); !ok {
		t.Fatalf("five unknown failures cooled the family down: %s", why)
	}
	hs := m.RouteHealth()
	if len(hs) != 1 || hs[0].InCooldown || hs[0].CooldownReason != diagnostics.Unknown {
		t.Fatalf("route health: %+v", hs)
	}
}

// engine_apply_cooldown asks for a cooldown; it is not a classified
// failure and is not subject to the no-cooldown rule.
func TestApplyCooldown_CoolsWhateverTheCategory(t *testing.T) {
	m := New()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	m.SetNow(func() time.Time { return now })
	m.Attempt("r1", "vless-reality")
	m.ApplyCooldown("r1", "vless-reality", diagnostics.Unknown, 0)
	if ok, _ := m.CanAttempt("r1", "vless-reality"); ok {
		t.Fatal("ApplyCooldown did not cool the route down")
	}
	hs := m.RouteHealth()
	if len(hs) != 1 || !hs[0].InCooldown || hs[0].CooldownReason != diagnostics.Unknown ||
		!hs[0].CooldownUntil.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("route health: %+v", hs)
	}
	m.SetNow(func() time.Time { return now.Add(6 * time.Minute) })
	if ok, _ := m.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatal("the cooldown did not run out")
	}
	m.ApplyCooldown("r1", "vless-reality", diagnostics.Unknown, time.Hour)
	if hs := m.RouteHealth(); !hs[0].CooldownUntil.Equal(now.Add(6*time.Minute + time.Hour)) {
		t.Fatalf("an explicit duration was not honoured: %+v", hs)
	}
}
