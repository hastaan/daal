package abi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/netmem"
	"daal/core/trust"
)

// The standby address on the recipient (connect_standby.go, standby.go).

// The test vector of specs/relaypack-v1.md: salt 00..0b, 203.0.113.20.
const (
	sbKeyText = "000G40 R40M3 0E209 185WP 03H2G"
	sbCommit  = "oLKATgHpOx6iddfCqnGCuDAi1XSE7ysXDZ1tUmE5HHY="
	sbAddr    = "203.0.113.20"
	sbSealed  = `{"v":1,"mode":"sealed","commit":"` + sbCommit + `"}`
	sbOpen    = `{"v":1,"mode":"open","server":"` + sbAddr + `"}`
)

const (
	sbPrimaryREALITY = `{"type":"vless","server":"198.51.100.10","server_port":443,"uuid":"u","tls":{"enabled":true,"server_name":"cover.example","reality":{"enabled":true,"public_key":"pk","short_id":"ab"}}}`
	sbOtherREALITY   = `{"type":"vless","server":"198.51.100.30","server_port":443,"uuid":"u","tls":{"enabled":true,"server_name":"cover.example","reality":{"enabled":true,"public_key":"pk2","short_id":"ab"}}}`
	sbShadowsocks    = `{"type":"shadowsocks","server":"198.51.100.10","server_port":8446,"method":"2022-blake3-aes-128-gcm","password":"a:b"}`
)

// packRoute makes a seeded route part of a RelayPack and stores its
// signed endpoint, as an import does.
func packRoute(t *testing.T, c *Core, id, pack string) {
	t.Helper()
	row, err := c.store.GetRoute(id)
	if err != nil {
		t.Fatal(err)
	}
	row.RelayPackID = pack
	if err := c.store.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	profile, err := c.store.GetSecret("route:" + id)
	if err != nil {
		t.Fatal(err)
	}
	var ep []byte
	if row.TransportFamily == "shadowsocks" {
		ep, _ = json.Marshal(bundle.Endpoint{V: bundle.EndpointVersion, Server: "198.51.100.10", Port: 8446,
			SSMethod: "2022-blake3-aes-128-gcm", SSServerKeySHA256: bundle.SSServerKeyDigest("a")})
	} else {
		ep = endpointOf(t, row.TransportFamily, profile)
	}
	if err := c.store.PutSecret(trust.RouteEndpointKey(id), ep); err != nil {
		t.Fatal(err)
	}
}

func putStandby(t *testing.T, c *Core, id, sb string) {
	t.Helper()
	if err := c.store.PutSecret(bundle.StandbyStoreKey(id), []byte(sb)); err != nil {
		t.Fatal(err)
	}
}

func standbyKeyCall(t *testing.T, pack, key string) StandbyKeyResult {
	t.Helper()
	body, err := StandbyKey(pack, key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, sbAddr) || strings.Contains(body, strings.ReplaceAll(sbKeyText, " ", "")) {
		t.Fatalf("the answer echoes the key or the address: %s", body)
	}
	var res StandbyKeyResult
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// engine_standby_key: a key is kept on every held route whose sealed
// commitment it opens (never on shadowsocks), and the answer is a
// closed word and a count.
func TestStandbyKey_KeepsAKeyOnlyWhereItOpensTheCommitment(t *testing.T) {
	rig := newAutoRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "shadowsocks", sbShadowsocks},
		{"r3", "vless-reality", sbOtherREALITY},
	})
	c := rig.c
	for _, id := range []string{"r1", "r2", "r3"} {
		packRoute(t, c, id, "p1")
	}
	if got := standbyKeyCall(t, "", sbKeyText); got.Outcome != StandbyKeyNoStandby {
		t.Fatalf("no standby held: %+v", got)
	}
	putStandby(t, c, "r1", sbSealed)
	putStandby(t, c, "r2", sbSealed) // the store never holds one for shadowsocks; ignored anyway
	if got := standbyKeyCall(t, "", "not a key"); got.Outcome != StandbyKeyMalformed {
		t.Fatalf("malformed: %+v", got)
	}
	// Another salt for the same address: no commitment matches.
	other := bundle.StandbyKeyBytes{0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 203, 0, 113, 20}
	if got := standbyKeyCall(t, "", other.Text()); got.Outcome != StandbyKeyNoMatch {
		t.Fatalf("a key for another commitment: %+v", got)
	}
	if got := standbyKeyCall(t, "p2", sbKeyText); got.Outcome != StandbyKeyNoStandby {
		t.Fatalf("another file: %+v", got)
	}
	// Typed the way a person does: lower case, dashes.
	typed := strings.ToLower(strings.ReplaceAll(sbKeyText, " ", "-"))
	if got := standbyKeyCall(t, "p1", typed); got.Outcome != StandbyKeyAccepted || got.Routes != 1 {
		t.Fatalf("accepted: %+v", got)
	}
	if kb, err := c.store.GetSecret(bundle.StandbyKeyStoreKey("r1")); err != nil || len(kb) != bundle.StandbyKeyLen {
		t.Fatalf("key not kept on r1: %v", err)
	}
	for _, id := range []string{"r2", "r3"} {
		if _, err := c.store.GetSecret(bundle.StandbyKeyStoreKey(id)); err == nil {
			t.Fatalf("key kept on %s", id)
		}
	}
	// The route may now be dialled at the address inside the key.
	row, _ := c.store.GetRoute("r1")
	if addr, ok := routeStandbyAddress(c.store, row); !ok || addr != sbAddr {
		t.Fatalf("standby address after the key: %q %v", addr, ok)
	}
	// The refresh walk's hook is the same check on the raw bytes.
	k, _ := bundle.ParseStandbyKeyText(sbKeyText)
	if n, err := (StandbyKeySink{}).AcceptStandbyKey("p1", k[:]); err != nil || n != 1 {
		t.Fatalf("sink: %d %v", n, err)
	}
	if n, _ := (StandbyKeySink{}).AcceptStandbyKey("p1", []byte{1, 2, 3}); n != 0 {
		t.Fatal("the sink kept a short key")
	}
}

// standbyRig answers each attempt by the address its active outbound
// dials: `alive` addresses carry, every other address is dead at the
// SYN.
type standbyRig struct {
	*autoRig
	alive   map[string]bool
	started []string
}

func newStandbyRig(t *testing.T, routes [][3]string) *standbyRig {
	rig := &standbyRig{autoRig: newAutoRig(t, routes), alive: map[string]bool{}}
	rig.stub.SetProofHook(func(ctx context.Context, cfg engine.ProofConfig) engine.ProofResult {
		id, _ := rig.c.activeRouteFromMemory()
		server := activeServer(t, rig.stub.LastConfig())
		rig.mu.Lock()
		rig.started = append(rig.started, id+"@"+server)
		ok := rig.alive[server]
		rig.mu.Unlock()
		if ok {
			return engine.ProofResult{OK: true, Attempts: 1}
		}
		return deadSYN()
	})
	return rig
}

func activeServer(t *testing.T, cfg []byte) string {
	t.Helper()
	var c struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		t.Fatalf("config: %v", err)
	}
	for _, ob := range c.Outbounds {
		if ob["tag"] == "active" {
			s, _ := ob["server"].(string)
			return s
		}
	}
	return ""
}

// The plan's order §4: a route whose address stops answering gets its
// standby — after the other direct routes, before the way in through
// Cloudflare — and nothing was fetched to find it. It is remembered for
// the network and is the route's variant in use.
func TestStandby_AddressStopGetsTheStandbyAfterTheDirectRoutes(t *testing.T) {
	cdn := newCDNFixture(t)
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
		{"r3", "websocket-tls", cdn.profile},
	})
	for _, id := range []string{"r1", "r2", "r3"} {
		packRoute(t, rig.c, id, "p1")
	}
	cdn.store(t, rig.c, "r3")
	putStandby(t, rig.c, "r1", sbOpen)
	rig.alive[sbAddr] = true
	res := rig.connectAuto()
	if !res.Connected || res.RouteID != "r1" || res.Variant != variantStandbyWord {
		t.Fatalf("got %+v", res)
	}
	if got := variants(res.Tried); !eq(got, []string{"r1//not_carrying", "r2//not_carrying", "r1/a:standby/carried"}) {
		t.Fatalf("tried %v (started %v)", got, rig.started)
	}
	if rig.started[len(rig.started)-1] != "r1@"+sbAddr {
		t.Fatalf("the standby attempt dialled %v", rig.started)
	}
	mem := netmemStore().LookupRouteMemory(activeNetworkID())
	if !mem["r1#a:standby"].CarriedLast() {
		t.Fatalf("standby not remembered: %v", mem)
	}
	if !canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("the route that carried at its standby is cooling down")
	}
}

// No standby without an address-shaped stop; none for a sealed standby
// without a key; and a key that opens it makes it dialable.
func TestStandby_SealedNeedsAKey(t *testing.T) {
	rig := newStandbyRig(t, [][3]string{{"r1", "vless-reality", sbPrimaryREALITY}})
	packRoute(t, rig.c, "r1", "p1")
	putStandby(t, rig.c, "r1", sbSealed)
	rig.alive[sbAddr] = true
	res := rig.connectAuto()
	if res.Connected {
		t.Fatalf("a sealed standby was dialled without a key: %+v", res)
	}
	for _, s := range rig.started {
		if strings.HasSuffix(s, "@"+sbAddr) {
			t.Fatalf("dialled the sealed standby: %v", rig.started)
		}
	}
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	rig.c.pm.Forgive("r1")
	res = rig.connectAuto()
	if !res.Connected || res.Variant != variantStandbyWord {
		t.Fatalf("after the key: %+v (started %v)", res, rig.started)
	}
}

// A reset at the hello is about the name: no standby for it.
func TestStandby_NameStopMovesNoAddress(t *testing.T) {
	rig2 := newLadderRig(t, [][3]string{{"r1", "vless-reality", sbPrimaryREALITY}})
	packRoute(t, rig2.c, "r1", "p1")
	putStandby(t, rig2.c, "r1", sbOpen)
	res := rig2.connectAuto()
	for _, tr := range res.Tried {
		if tr.Variant == variantStandbyWord {
			t.Fatalf("a name-shaped stop moved the address: %v", variants(res.Tried))
		}
	}
}

// The variant is held to the signed endpoint like the route: the
// guard runs on the moved outbound, and a standby the store no longer
// names (or one on shadowsocks) is never dialled.
func TestStandby_GuardRunsOnTheMovedOutbound(t *testing.T) {
	rig := newAutoRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "shadowsocks", sbShadowsocks},
	})
	c := rig.c
	packRoute(t, c, "r1", "p1")
	packRoute(t, c, "r2", "p1")
	putStandby(t, c, "r1", sbOpen)
	putStandby(t, c, "r2", sbOpen)
	sb := routeVariant{standby: true}
	c.mu.Lock()
	_, _, err := c.prepareRouteVariant("r1", false, false, &sb)
	c.mu.Unlock()
	if err != nil {
		t.Fatalf("the open standby was refused: %v", err)
	}
	c.mu.Lock()
	_, _, err = c.prepareRouteVariant("r2", false, false, &sb)
	c.mu.Unlock()
	if err == nil {
		t.Fatal("a shadowsocks route was given a standby variant")
	}
	// The standby goes (a newer pack without `_standby`): the variant
	// with it, even as the variant in use.
	c.setVariantInUse("r1", sb)
	_ = c.store.DeleteSecret(bundle.StandbyStoreKey("r1"))
	c.mu.Lock()
	_, _, err = c.prepareRouteVariant("r1", false, false, &sb)
	c.mu.Unlock()
	if err == nil {
		t.Fatal("a standby the store no longer names was built")
	}
	c.mu.Lock()
	_, body, err := c.prepareRouteVariant("r1", false, false, nil)
	c.mu.Unlock()
	if err != nil || activeServer(t, body) != "198.51.100.10" {
		t.Fatalf("the route did not fall back to its committed server: %v", err)
	}
	if parsed, ok := parseVariantSuffix(variantStandbyWord); !ok || !parsed.standby {
		t.Fatal("the standby word does not read back")
	}
	if _, ok := parseVariantSuffix("a:standby" + netmem.VariantSep + "d:sni-cut"); ok {
		t.Fatal("a standby combined with a preset reads back")
	}
}

// The end-to-end lab's `standby-open` op in small: connected on a one-route file,
// the relay's address stops answering — the engine's own fall-over pass
// moves to the standby, with nothing fetched and nobody asked.
func TestStandby_FallOverMovesToTheStandbyWhileConnected(t *testing.T) {
	rig := newStandbyRig(t, [][3]string{{"r1", "vless-reality", sbPrimaryREALITY}})
	fastRecheck(rig.c)
	packRoute(t, rig.c, "r1", "p1")
	putStandby(t, rig.c, "r1", sbOpen)
	rig.mu.Lock()
	rig.alive["198.51.100.10"] = true
	rig.mu.Unlock()
	if res := rig.connectAuto(); !res.Connected || res.Variant != "" {
		t.Fatalf("got %+v", res)
	}
	rig.mu.Lock()
	rig.alive = map[string]bool{sbAddr: true}
	rig.mu.Unlock()
	rig.c.kickLiveness()
	waitFor(t, "the engine to be connected on r1 at its standby", func() bool {
		a := autoBlock(t)
		st, _ := rig.c.check.get()
		return a["state"] == AutoStateConnected && a["route_id"] == "r1" && a["variant"] == variantStandbyWord && st == RouteCheckOK
	})
}

// COLD-CODE-WORDING (walk 2026-12-12). A file made before the standby
// was turned on holds no standby, so no code can be used for it. When
// the phone also holds a file that does, a code that opens nothing
// cannot be pinned on either file (a code carries no mark of its file),
// so the answer names both cases; with no such older file it stays
// no_match, and for the older file alone it is no_standby. Matching is
// unchanged: the right code is still accepted, and only where it opens
// the commitment.
func TestStandbyKey_ACodeBesideAFileWithoutAStandby(t *testing.T) {
	rig := newAutoRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r3", "vless-reality", sbOtherREALITY},
	})
	c := rig.c
	packRoute(t, c, "r1", "fresh")
	packRoute(t, c, "r3", "cold")
	putStandby(t, c, "r1", sbSealed)
	other := bundle.StandbyKeyBytes{0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 203, 0, 113, 20}

	if got := standbyKeyCall(t, "", other.Text()); got.Outcome != StandbyKeyNoMatchOrNoStandby || got.Routes != 0 {
		t.Fatalf("every file, a code that opens nothing, an older file held: %+v", got)
	}
	if got := standbyKeyCall(t, "fresh", other.Text()); got.Outcome != StandbyKeyNoMatch {
		t.Fatalf("the file with the standby alone: %+v", got)
	}
	if got := standbyKeyCall(t, "cold", other.Text()); got.Outcome != StandbyKeyNoStandby {
		t.Fatalf("the older file alone: %+v", got)
	}
	for _, id := range []string{"r1", "r3"} {
		if _, err := c.store.GetSecret(bundle.StandbyKeyStoreKey(id)); err == nil {
			t.Fatalf("a key that opens nothing was kept on %s", id)
		}
	}
	// The right code is accepted, on the file it opens only.
	if got := standbyKeyCall(t, "", sbKeyText); got.Outcome != StandbyKeyAccepted || got.Routes != 1 {
		t.Fatalf("the right code: %+v", got)
	}
	if _, err := c.store.GetSecret(bundle.StandbyKeyStoreKey("r3")); err == nil {
		t.Fatal("the key was kept on the older file")
	}

	// An open standby is a standby: that file needs no code, and a code
	// that opens nothing is just no_match.
	putStandby(t, c, "r3", sbOpen)
	if got := standbyKeyCall(t, "", other.Text()); got.Outcome != StandbyKeyNoMatch {
		t.Fatalf("beside a file with an open standby: %+v", got)
	}
}

// ---- wave 10: what the phone already learned on this network ----------

// spendSideAllowance uses up this network's hourly side-probe allowance,
// as a busy test day did (wave 9 home session), and returns how many
// probes it now holds.
func spendSideAllowance(c *Core) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := 0; i < sideProbesPerHour; i++ {
		c.ladderNoteLocked()
	}
	return len(c.side.perNet[activeNetworkID()])
}

func sideSpent(c *Core) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.side.perNet[activeNetworkID()])
}

// standbyCarriedHere: a first pass on "home" where the route's address is
// dead and its standby carries, so r1#a:standby is remembered here.
func standbyCarriedHere(t *testing.T) *standbyRig {
	t.Helper()
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
	})
	for _, id := range []string{"r1", "r2"} {
		packRoute(t, rig.c, id, "p1")
	}
	putStandby(t, rig.c, "r1", sbOpen)
	onNetwork(t, "home")
	rig.mu.Lock()
	rig.alive[sbAddr] = true
	rig.mu.Unlock()
	res := rig.connectAuto()
	if !res.Connected || res.RouteID != "r1" || res.Variant != variantStandbyWord {
		t.Fatalf("premise: the standby carries here: %+v", res)
	}
	if !netmemStore().LookupRouteMemory(activeNetworkID())["r1#a:standby"].CarriedLast() {
		t.Fatal("premise: the standby is remembered here")
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	return rig
}

// RESTORE-NO-STANDBY (wave 9 home session): the network's hourly
// allowance was spent by the day's tests, and the standby that last
// carried on this Wi-Fi was refused as a side probe ("standby
// stop=hourly"). The allowance is for addresses this network has not
// seen work: a remembered standby is neither refused nor counted.
func TestStandby_RememberedStandbyIsNotHeldToTheHourlyAllowance(t *testing.T) {
	rig := standbyCarriedHere(t)
	// Three days on: still remembered here, but no longer the route's
	// first attempt (confidence 1/8), so it comes as the ladder's standby.
	setClock(t, time.Now().Add(72*time.Hour))
	clearCooldowns(rig.c)
	n := spendSideAllowance(rig.c)
	logs := logTap(t)
	res := rig.connectAuto()
	if !res.Connected || res.RouteID != "r1" || res.Variant != variantStandbyWord {
		t.Fatalf("got %+v (tried %v)", res, variants(res.Tried))
	}
	got := variants(res.Tried)
	if got[len(got)-1] != "r1/a:standby/carried" {
		t.Fatalf("tried %v", got)
	}
	if sideSpent(rig.c) != n {
		t.Fatalf("the remembered standby spent the allowance: %d -> %d", n, sideSpent(rig.c))
	}
	if l := logs(); strings.Contains(l, "stop=hourly") || !strings.Contains(l, "remembered=true") {
		t.Fatalf("log:\n%s", l)
	}
}

// The rule the allowance exists for is unchanged: a standby that never
// carried here waits for the allowance.
func TestStandby_UnknownStandbyStillWaitsForTheAllowance(t *testing.T) {
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
	})
	for _, id := range []string{"r1", "r2"} {
		packRoute(t, rig.c, id, "p1")
	}
	putStandby(t, rig.c, "r1", sbOpen)
	onNetwork(t, "home")
	rig.mu.Lock()
	rig.alive[sbAddr] = true
	rig.mu.Unlock()
	spendSideAllowance(rig.c)
	logs := logTap(t)
	res := rig.connectAuto()
	for _, tr := range res.Tried {
		if tr.Variant == variantStandbyWord {
			t.Fatalf("an unknown standby was tried with the allowance spent: %v", variants(res.Tried))
		}
	}
	if !strings.Contains(logs(), "standby stop=hourly") {
		t.Fatalf("log:\n%s", logs())
	}
}

// The other half of RESTORE-NO-STANDBY: a pass that dialled the given-back
// addresses cooled every route, and every later pass (a person's "Try
// again" included) was `all_cooling_down` with nothing to try. The
// route's remembered variant is not held back by the route's cooldown:
// it goes first, and its failure charges the route nothing.
func TestStandby_RememberedStandbyGoesFirstPastTheRouteCooldown(t *testing.T) {
	rig := standbyCarriedHere(t)
	cool := func() {
		rig.c.mu.Lock()
		rig.c.pm.Failed("r1", "vless-reality", diagnostics.TCPConnectTimeout)
		rig.c.pm.Failed("r2", "vless-reality", diagnostics.TCPConnectTimeout)
		rig.c.mu.Unlock()
	}
	cool()
	if canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("premise: r1 cools down")
	}
	res := rig.connectAuto()
	if !res.Connected || res.RouteID != "r1" || res.Variant != variantStandbyWord || res.Verdict == AutoVerdictAllCoolingDown {
		t.Fatalf("got %+v (tried %v)", res, variants(res.Tried))
	}
	var first *AutoTried
	sawR2 := false
	for i := range res.Tried {
		tr := res.Tried[i]
		if tr.Result == AutoResultRefused {
			if tr.RouteID == "r2" && tr.Refused == ConnectRefusedCooldown {
				sawR2 = true
			}
			continue
		}
		if first == nil {
			first = &res.Tried[i]
		}
	}
	if first == nil || first.RouteID != "r1" || first.Variant != variantStandbyWord || first.Result != AutoResultCarried || first.Why != AutoWhyCarriedHere {
		t.Fatalf("first attempt: %+v (tried %v)", first, variants(res.Tried))
	}
	if !sawR2 {
		t.Fatalf("r2 is not left out for its cooldown: %+v", res.Tried)
	}
	if !canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("r1 still cools down after it carried at its standby")
	}

	// The standby is dead too: it is tried, fails as the variant alone,
	// and the route's cooldown is what it was.
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	cool()
	before := pmCooldownUntil(rig.c, "r1")
	rowBefore, _ := rig.c.store.GetRoute("r1")
	rig.mu.Lock()
	rig.alive = map[string]bool{}
	rig.mu.Unlock()
	res = rig.connectAuto()
	if res.Connected || res.Verdict == AutoVerdictAllCoolingDown {
		t.Fatalf("got %+v (tried %v)", res, variants(res.Tried))
	}
	found := false
	for _, s := range variants(res.Tried) {
		if s == "r1/a:standby/not_carrying" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the remembered standby was not tried: %v", variants(res.Tried))
	}
	if after := pmCooldownUntil(rig.c, "r1"); !after.Equal(before) {
		t.Fatalf("the variant's failure moved the route's cooldown: %v -> %v", before, after)
	}
	rowAfter, _ := rig.c.store.GetRoute("r1")
	if rowAfter.LastFailureCategory != rowBefore.LastFailureCategory || rowAfter.LastFailureBucket != rowBefore.LastFailureBucket || rowAfter.ConsecutiveFailures != rowBefore.ConsecutiveFailures {
		t.Fatalf("the variant's failure was filed on the route: %+v -> %+v", rowBefore, rowAfter)
	}
}

// The fall-over's standby (ladderLostStandby) follows the same rule.
func TestStandby_LostStandbyWantedWithTheAllowanceSpent(t *testing.T) {
	rig := newAutoRig(t, [][3]string{{"r1", "vless-reality", sbPrimaryREALITY}})
	c := rig.c
	packRoute(t, c, "r1", "p1")
	putStandby(t, c, "r1", sbOpen)
	onNetwork(t, "home")
	spendSideAllowance(c)
	lost := autoLost{routeID: "r1", family: "vless-reality", cat: diagnostics.TCPConnectTimeout}
	wanted := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.ladderLostStandbyWantedLocked(lost)
	}
	if wanted() {
		t.Fatal("an unknown standby was wanted with the allowance spent")
	}
	c.rememberOutcome(netmem.VariantKey("r1", variantStandbyWord), netmem.RouteOutcome{Carried: true, HasSetup: true, SetupMs: 300})
	if !wanted() {
		t.Fatal("the standby that carried here was refused for the allowance")
	}
	// It went dark since: a try that got no answer ends the exemption.
	c.mu.Lock()
	c.standbySilentLocked("r1", diagnostics.TCPConnectTimeout)
	c.mu.Unlock()
	if wanted() {
		t.Fatal("a standby that went unanswered after its carry is still exempt from the allowance")
	}
	// Carried again: exempt again.
	c.rememberOutcome(netmem.VariantKey("r1", variantStandbyWord), netmem.RouteOutcome{Carried: true, HasSetup: true, SetupMs: 300})
	if !wanted() {
		t.Fatal("a standby that carried again is held to the allowance")
	}
}

// engine-B-1: the exemption is for a standby that carried here and has
// not gone unanswered since — not for good. Once remembered, the old
// success never ages to zero (Confidence halves to a floor), so without
// this a standby that went dark was dialled every pass, past the
// allowance, for as long as the record lived.
func TestStandby_ADarkRememberedStandbyIsHeldToTheAllowanceAgain(t *testing.T) {
	rig := standbyCarriedHere(t)
	setClock(t, time.Now().Add(72*time.Hour)) // remembered, no longer first
	rig.mu.Lock()
	rig.alive[sbAddr] = false
	rig.mu.Unlock()
	spendSideAllowance(rig.c)
	clearCooldowns(rig.c)
	logs := logTap(t)
	res := rig.connectAuto()
	tried := 0
	for _, tr := range res.Tried {
		if tr.Variant == variantStandbyWord {
			tried++
		}
	}
	if tried != 1 || !strings.Contains(logs(), "remembered=true") {
		t.Fatalf("first dark pass: standby tried %d times (want 1, remembered): %v\n%s", tried, variants(res.Tried), logs())
	}
	if m := rig.c.routeMemory()["r1#a:standby"]; m.SilentSeq < m.CarriedSeq {
		t.Fatalf("the unanswered standby left no mark: %+v", m)
	}
	clearCooldowns(rig.c)
	logs2 := logTap(t)
	res = rig.connectAuto()
	for _, tr := range res.Tried {
		if tr.Variant == variantStandbyWord {
			t.Fatalf("a dark standby was tried again past the spent allowance: %v", variants(res.Tried))
		}
	}
	if !strings.Contains(logs2(), "standby stop=hourly") {
		t.Fatalf("log:\n%s", logs2())
	}
}

// engine-B-2: a pass whose first attempt for a route is its remembered
// standby does not queue that standby again after the plain route also
// fails: one standby attempt per route per pass.
func TestStandby_RememberedStandbyFirstIsTheOneStandbyAttempt(t *testing.T) {
	rig := standbyCarriedHere(t)
	rig.mu.Lock()
	rig.alive[sbAddr] = false
	rig.mu.Unlock()
	clearCooldowns(rig.c)
	res := rig.connectAuto()
	got := variants(res.Tried)
	if len(got) == 0 || got[0] != "r1/a:standby/not_carrying" {
		t.Fatalf("first attempt is not the remembered standby: %v", got)
	}
	n := 0
	for _, tr := range res.Tried {
		if tr.RouteID == "r1" && tr.Variant == variantStandbyWord {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the standby was tried %d times in one pass: %v", n, got)
	}
}

// Why the host must name the network before the engine chooses
// (RESTORE-BEFORE-NETWORK): what the phone learned is kept per named
// network. An engine that has not been told one — a fresh process, the
// first report not yet in — reads the shared "no network" bucket, where
// the standby that carried at home is not; told, it is.
func TestStandby_MemoryIsTheNamedNetworks(t *testing.T) {
	standbyCarriedHere(t)
	resetNetmemForShutdown() // as a new process starts
	if activeNetworkID() != netmem.SentinelUnset {
		t.Fatal("premise: no network named")
	}
	if _, ok := mustCore().routeMemory()["r1#a:standby"]; ok {
		t.Fatal("the unnamed network holds home's memory")
	}
	onNetwork(t, "home")
	if !mustCore().routeMemory()["r1#a:standby"].CarriedLast() {
		t.Fatal("home's memory is not back once home is named")
	}
}
