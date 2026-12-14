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
func TestFailed_CoolsDownExactlyTheCensorshipClasses(t *testing.T) {
	for _, cat := range allCategories {
		m := New()
		m.Attempt("r1", "vless-reality")
		m.Failed("r1", "vless-reality", cat)
		ok, _ := m.CanAttempt("r1", "vless-reality")
		if want := !diagnostics.IsCensorshipClass(cat); ok != want {
			t.Errorf("%s: may be tried at once = %t, want %t (IsCensorshipClass %t)", cat, ok, want, !want)
		}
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
