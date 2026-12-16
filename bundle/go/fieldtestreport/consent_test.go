package fieldtestreport

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The VPN permission step (field finding 2026-12-15: another app's
// Always-on VPN closed Android's permission screen unseen): its `vpn`
// words, the optional elapsed_ms / other_vpn, and networks[].other_vpn.
// Optional means absent on the wire when not said, so a bundle from an
// older phone (none of them) still parses, and a null is refused.
func TestVPNPermissionStepRoundTrips(t *testing.T) {
	b := sampleBundle(t)
	ms, yes := 180, true
	b.Life = append(b.Life,
		Life{At: at(-50), Kind: LifeKindVPN, VPN: &LifeVPN{What: "consent_asked", Origin: "user", Why: "prepare", OtherVPN: &yes}},
		Life{At: at(-49), Kind: LifeKindVPN, VPN: &LifeVPN{What: "consent_blocked", Origin: "user", Why: "fast_return", ElapsedMS: &ms, OtherVPN: &yes}},
		Life{At: at(-48), Kind: LifeKindVPN, VPN: &LifeVPN{What: "consent_denied", Origin: "user", Why: "person", ElapsedMS: ip(4200)}},
		Life{At: at(-47), Kind: LifeKindVPN, VPN: &LifeVPN{What: "start_failed", Origin: "user", Why: "securityexception"}},
	)
	b.Networks[0].OtherVPN = &yes
	raw := mustJSON(t, b)
	for _, want := range []string{`"what":"consent_blocked"`, `"elapsed_ms":180`, `"other_vpn":true`} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Fatalf("%s missing from %s", want, raw)
		}
	}
	back, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if again := mustJSON(t, back); !bytes.Equal(again, raw) {
		t.Fatalf("round trip changed the bundle\n%s\n%s", raw, again)
	}
	got := back.Life[len(back.Life)-3].VPN
	if got.ElapsedMS == nil || *got.ElapsedMS != 180 || got.OtherVPN == nil || !*got.OtherVPN {
		t.Fatalf("consent_blocked: %+v", got)
	}
	if v := back.Life[len(back.Life)-1].VPN; v.ElapsedMS != nil || v.OtherVPN != nil {
		t.Fatalf("absent members came back: %+v", v)
	}
	if back.Networks[0].OtherVPN == nil || back.Networks[1].OtherVPN != nil {
		t.Fatalf("networks other_vpn: %+v", back.Networks)
	}
}

func TestOlderBundleWithoutTheNewMembersStillParses(t *testing.T) {
	raw := mustJSON(t, sampleBundle(t))
	// (ladder walks have an elapsed_ms of their own.)
	if bytes.Contains(raw, []byte(`other_vpn`)) || bytes.Contains(raw, []byte(`"what":"start","gen":3,"origin":"stay_on","why":"boot","retry":0,`)) {
		t.Fatal("premise: the sample has none of the new members")
	}
	if _, err := Parse(raw); err != nil {
		t.Fatal(err)
	}
}

func TestVPNPermissionStepRefusals(t *testing.T) {
	b := sampleBundle(t)
	b.Life = append(b.Life, Life{At: at(-49), Kind: LifeKindVPN, VPN: &LifeVPN{What: "consent_blocked", Origin: "user", Why: "fast_return", ElapsedMS: ip(180)}})
	good := mustJSON(t, b)
	last := func(c map[string]any) map[string]any {
		l := c["life"].([]any)
		return l[len(l)-1].(map[string]any)
	}
	mutate := func(f func(map[string]any)) []byte {
		var c map[string]any
		if err := json.Unmarshal(good, &c); err != nil {
			t.Fatal(err)
		}
		f(c)
		out, _ := json.Marshal(c)
		return out
	}
	for name, raw := range map[string][]byte{
		"null elapsed":        mutate(func(c map[string]any) { last(c)["elapsed_ms"] = nil }),
		"negative elapsed":    mutate(func(c map[string]any) { last(c)["elapsed_ms"] = -1 }),
		"null other_vpn":      mutate(func(c map[string]any) { last(c)["other_vpn"] = nil }),
		"other app named":     mutate(func(c map[string]any) { last(c)["other_vpn_app"] = "com.psiphon3" }),
		"unknown what":        mutate(func(c map[string]any) { last(c)["what"] = "consent" }),
		"elapsed on watchdog": mutate(func(c map[string]any) { c["life"].([]any)[3].(map[string]any)["elapsed_ms"] = 1 }),
		"null net other_vpn":  mutate(func(c map[string]any) { c["networks"].([]any)[0].(map[string]any)["other_vpn"] = nil }),
	} {
		if _, err := Parse(raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if !VPNWhats["consent_blocked"] || !VPNWhats["consent_asked"] || !VPNWhats["consent_denied"] || !VPNWhats["start_failed"] {
		t.Fatal("VPNWhats lacks a permission-step word")
	}
}
