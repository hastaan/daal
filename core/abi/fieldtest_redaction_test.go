//go:build !nofieldtest

package abi

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	ftr "daal/bundle-go/fieldtestreport"
	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/fieldtest"
	"daal/core/refresh"
	"daal/core/trust"
)

// The field-test redaction gate (specs/field-test-v1.md §13 L9, §3.5).
//
// A test phone's report travels through Google's front to an inbox on a
// Google account, or as armored text through a messenger. Even in test
// mode it must never carry a relay private key, a REALITY key or short
// id, a route's user id or password, a standby key or code, a report
// key, the inbox's write key, the tester's slot or token, recovery
// words, a cloud or GitHub token — nor the relay's address, port, cover
// names, CDN host or the Test relay's address. The ONLY addresses it may
// carry are the tester's own (owner decision 2026-12-13): the public IP
// the trace saw, the link's resolvers, and the DNS answers for the fixed
// public names, each in its named field of §3.5 rule 3.
//
// This test plants every one of those in a real engine's store and in
// every free-text path into the recorder (engine log lines, export
// errors, proof errors, the network test's per-step lines, its notes,
// its test log and side-probe messages), drives test mode through a
// failed pass, a ladder walk, a network test with its test block,
// lifecycle events, an upload attempt and a reconnect, and then opens
// every queued report, the person's full bundle, its short bundle and
// its armor. None of the planted values may come out.
//
// tools/check-fieldtest-redaction.sh runs it with DAAL_FT_REPORT_OUT
// set and greps what it wrote a second time, with its own patterns.

// Planted values. Every host name carries "leakgate", so finding that
// word anywhere means some part of a relay name leaked.
const (
	ftlRelayHost   = "relay-ft9.leakgate.example.org"
	ftlRelayIP     = "203.0.113.91"
	ftlRelayIPv6   = "2001:db8:91::91"
	ftlRelayPort   = 47123
	ftlCover1      = "cover-ft9.leakgate-cover.net"
	ftlCover2      = "news-ft9.leakgate-cover.net"
	ftlCDNHost     = "cdn-ft9.leakgate-cdn.example.net"
	ftlTestRelay   = "testrelay-ft9.leakgate.example.com"
	ftlTestRelayIP = "198.18.91.7"
	ftlStandbyIP   = "203.0.113.92"
	ftlWSPath      = "/leakgate-ws-path"
	ftlIDNHost     = "relay-ft9.leakgate.xn--p1ai"
	ftlUUID1       = "7c1e5a90-3b2d-4f6e-9a8b-1c2d3e4f5a6b"
	ftlUUID2       = "0d9c8b7a-6f5e-4d3c-8b2a-19f8e7d6c5b4"
	ftlUUID3       = "e3f1a2b4-c5d6-4e7f-a8b9-0c1d2e3f4a5b"
	ftlPassword    = "pw-leakgate-hunter2-xyzzy"
	ftlUser        = "leakgate-user"
	ftlPBK         = "LgPbk7qWm2ZpR9xTb4NvC8yHd3JfG6sKa1EuYo5Xi0w"
	ftlSID         = "5a7b3c1d"
	ftlRealityPriv = "LgRpv3hJk8sQ2wE5rT7yU1iO9pA4sD6fG0hJ2kL4zXc"
	ftlRelayPriv   = "AGE-SECRET-KEY-1LEAKGATERELAYPRIVATEKEY0000000000000000000000000QQ"
	ftlHetzner     = "LgHz9aB8cD7eF6gH5iJ4kL3mN2oP1qR0sT9uV8wX7yZ6aB5cD4eF3gH2iJ1kL0mN"
	ftlCloudflare  = "LgCf_0123456789abcdefABCDEF-ghijklmnopqr"
	ftlGitHub      = "ghp_LgGh0123456789abcdefABCDEFghijklmnop"
	ftlRecovery    = "abandon ability absorb abstract absurd access accident account accuse achieve acid acoustic"
	ftlDropURL     = "https://script.google.com/macros/s/AKfycbLeakGateDeploy0123456789_-abcXYZ/exec"
	ftlDropID      = "AKfycbLeakGateDeploy0123456789_-abcXYZ"
	ftlDailyPack   = "pack-leakgate-daily"
	ftlTestPack    = "pack-leakgate-test"

	// Allowed: the tester's own network (owner decision).
	ftlTesterIP   = "198.51.100.77"
	ftlLinkDNS4   = "192.0.2.53"
	ftlLinkDNS6   = "2001:db8::53"
	ftlPrivateDNS = "dns.google"
)

// Fixed byte secrets (hex/base64 forms are planted).
var (
	ftlDropKey   = bytes.Repeat([]byte{0x5a, 0xc3}, 16)
	ftlReportKey = bytes.Repeat([]byte{0x7e, 0x19, 0xa4, 0x02}, 8)
	ftlSlotBytes = []byte{0x4c, 0x47, 0x74, 0x65, 0x73, 0x74, 0x39, 0x10}
)

// ftlAllowedPaths are the only paths an address may sit at (§3.5 rule
// 3); ftlAllowedIPs says which addresses.
var ftlAllowedPaths = map[string]bool{
	"networks[].dns_servers[]":      true,
	"networks[].public_ip":          true,
	"probe.test.resolvers[]":        true,
	"probe.test.trace.ip":           true,
	"probe.test.probes[].answers[]": true,
	"probe.test.probes[].resolver":  true,
	"networks[].private_dns_name":   true,
}

// ftlSamplePath is L3's sample v2 report with a test block.
var ftlSamplePath = filepath.Join("..", "..", "test-rigs", "field-probe", "sample-report-v2-test.json")

var (
	reFTLIPv4  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reFTLIPv6  = regexp.MustCompile(ipv6Shape)
	reFTLIndex = regexp.MustCompile(`\[\d+\]`)
)

func TestFieldTestRedaction_RealBundlesCarryNoSecrets(t *testing.T) {
	ftGuardNetwork(t)
	// recent_errors is process-wide: start (and leave) it empty, so what
	// another test noted cannot decide this one's diagnostics.
	clearRecent := func() {
		recentErrMu.Lock()
		recentErrBuf = nil
		recentErrMu.Unlock()
	}
	clearRecent()
	t.Cleanup(clearRecent)
	slot := base64.RawURLEncoding.EncodeToString(ftlSlotBytes)
	tok := bundle.FieldTestDropToken(ftlDropKey, slot)
	standbyKey := ftlStandbyKey(t)
	standbyCommit := bundle.StandbyCommit(standbyKey)

	routes := [][3]string{
		{"r1", "vless-reality", fmt.Sprintf(`{"type":"vless","server":%q,"server_port":%d,"uuid":%q,"tls":{"enabled":true,"server_name":%q,"reality":{"enabled":true,"public_key":%q,"short_id":%q,"private_key":%q}}}`,
			ftlRelayHost, ftlRelayPort, ftlUUID1, ftlCover1, ftlPBK, ftlSID, ftlRealityPriv)},
		{"r2", "websocket-tls", fmt.Sprintf(`{"type":"vless","server":%q,"server_port":%d,"uuid":%q,"transport":{"type":"ws","path":%q,"headers":{"Host":%q}},"tls":{"enabled":true,"server_name":%q}}`,
			ftlRelayIP, ftlRelayPort, ftlUUID2, ftlWSPath, ftlCDNHost, ftlCDNHost)},
		{"r3", "naive", fmt.Sprintf(`{"type":"naive","server":%q,"server_port":%d,"username":%q,"password":%q,"tls":{"enabled":true,"server_name":%q}}`,
			ftlRelayIPv6, ftlRelayPort, ftlUser, ftlPassword, ftlIDNHost)},
		{"t1", "vless-reality", fmt.Sprintf(`{"type":"vless","server":%q,"server_port":%d,"uuid":%q,"tls":{"enabled":true,"server_name":%q}}`,
			ftlTestRelay, ftlRelayPort+1, ftlUUID3, ftlCover2)},
	}
	ar := newAutoRig(t, routes)
	c := ar.c

	// The tester's member and the signed gate on the daily relay (r1).
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var priv, pub [32]byte
	copy(priv[:], k.Bytes())
	copy(pub[:], k.PublicKey().Bytes())
	m := bundle.FieldTestMember{Until: nowUTC().AddDate(0, 0, 20).Format("2006-01-02"),
		ReportTo: fieldreport.EncodeAddress(pub), Drop: ftlDropURL, Slot: slot, Tok: tok}
	slots := []string{bundle.FieldTestSlotRef(slot)}
	for i := 0; len(slots) < bundle.FieldTestGateSlots; i++ {
		slots = append(slots, bundle.FieldTestSlotRef(fmt.Sprintf("decoy%06d", i)))
	}
	gate, err := bundle.MarshalFieldTestGate(bundle.FieldTestGate{Until: m.Until, ReportTo: m.ReportTo,
		DropRef: bundle.FieldTestDropRef(m.Drop), Slots: slots})
	if err != nil {
		t.Fatal(err)
	}
	covers := fmt.Sprintf(`{"v":1,"names":[{"id":1,"name":%q,"class":"foreign","reality":true},{"id":2,"name":%q,"class":"cdn","cdn":"cloudflare"}]}`, ftlCover1, ftlCover2)
	ftlSetRow(t, c, "r1", ftlDailyPack, `{"_field_test":`+string(gate)+`,"_cover_names":`+covers+`}`)
	// r2 and r3 hold no signed endpoint (as pasted routes): they reach
	// the dialler, whose errors name the relay.
	ftlSetRow(t, c, "r2", "", `{"_cover_names":`+covers+`}`)
	// The separate Test relay (§2.1), its report address, its signed
	// endpoint and standby.
	var tpub [32]byte
	copy(tpub[:], bytes.Repeat([]byte{0x42}, 32))
	ftlSetRow(t, c, "t1", ftlTestPack, `{"_report_to":"`+fieldreport.EncodeAddress(tpub)+`"}`)
	mb, err := bundle.MarshalFieldTestMember(m)
	if err != nil {
		t.Fatal(err)
	}
	put := func(key string, val []byte) {
		t.Helper()
		if err := c.store.PutSecret(key, val); err != nil {
			t.Fatal(err)
		}
	}
	put(bundle.FieldTestMemberStoreKey("r1"), mb)
	put(trust.RouteEndpointSignedAtKey("r1"), []byte(nowUTC().AddDate(0, 0, -2).Format(time.RFC3339)))
	// r1's and t1's signed endpoints do not match their profiles: the
	// guard refuses them, and its error is one more path to the log.
	put(trust.RouteEndpointKey("r1"), []byte(fmt.Sprintf(`{"v":1,"server":%q,"port":%d,"server_name":%q,"cdn":"cloudflare","edge_seeds":["198.18.0.0/24"]}`, ftlCDNHost, ftlRelayPort, ftlCDNHost)))
	put(trust.RouteEndpointKey("t1"), []byte(fmt.Sprintf(`{"v":1,"server":%q,"port":%d,"server_name":%q}`, ftlTestRelayIP, ftlRelayPort+1, ftlCover2)))
	put(bundle.StandbyStoreKey("r1"), []byte(fmt.Sprintf(`{"v":1,"mode":"sealed","commit":%q}`, standbyCommit)))
	put(bundle.StandbyStoreKey("t1"), []byte(fmt.Sprintf(`{"v":1,"mode":"open","server":%q}`, ftlStandbyIP)))
	put(bundle.StandbyKeyStoreKey("r1"), standbyKey[:])
	// Secrets a phone should never hold, planted anyway: a leak path
	// that reads secrets_kv wholesale would find them.
	put("relay-private:r1", []byte(ftlRelayPriv))
	put("report-private:t1", []byte(hex.EncodeToString(ftlReportKey)))
	put("fieldtest-drop-key-planted", ftlDropKey)

	c.fieldTestEvaluate("test", false)
	s := ftSess.Load()
	if s == nil || !fieldTestOn() {
		v, err := c.fieldTestVerdict()
		t.Fatalf("premise: test mode not on: %+v %v", v, err)
	}

	planted := []string{
		ftlRelayHost, ftlRelayIP, ftlRelayIPv6, fmt.Sprintf(":%d", ftlRelayPort), fmt.Sprintf(":%d", ftlRelayPort+1),
		ftlCover1, ftlCover2, ftlCDNHost, ftlTestRelay, ftlTestRelayIP, ftlStandbyIP, ftlWSPath, ftlIDNHost,
		ftlUUID1, ftlUUID2, ftlUUID3, ftlPassword, ftlUser, ftlPBK, ftlSID, ftlRealityPriv, ftlRelayPriv,
		ftlHetzner, ftlCloudflare, ftlGitHub, ftlRecovery, ftlDropURL, ftlDropID, ftlDailyPack, ftlTestPack,
		slot, tok, standbyKey.Text(), standbyCommit,
		hex.EncodeToString(ftlDropKey), base64.StdEncoding.EncodeToString(ftlDropKey), base64.RawURLEncoding.EncodeToString(ftlDropKey),
		hex.EncodeToString(ftlReportKey), hex.EncodeToString(standbyKey[:]), base64.StdEncoding.EncodeToString(standbyKey[:]),
		// Parts that name the relay on their own.
		"leakgate", "relay-ft9", "testrelay-ft9", "cover-ft9", "cdn-ft9",
		// The first words of the recovery phrase (a cut phrase still leaks).
		"abandon ability absorb abstract",
	}
	if raw, err := os.ReadFile(ftlSamplePath); err == nil {
		for _, p := range planted {
			if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(p)) {
				t.Fatalf("premise: the sample report already holds the planted %q: pick another", p)
			}
		}
	}
	secretLine := strings.Join([]string{
		"dial", ftlRelayHost + fmt.Sprintf(":%d", ftlRelayPort), ftlRelayIP, "[" + ftlRelayIPv6 + "]", ftlCDNHost, ftlCover1,
		"uuid=" + ftlUUID1, "password=" + ftlPassword, "pbk=" + ftlPBK, "sid=" + ftlSID, "key=" + ftlRealityPriv,
		ftlRelayPriv, ftlHetzner, ftlCloudflare, ftlGitHub, ftlDropURL, "slot " + slot, "tok " + tok,
		"code " + standbyKey.Text(), "report " + hex.EncodeToString(ftlReportKey), "drop " + hex.EncodeToString(ftlDropKey),
		"test relay " + ftlTestRelay + " " + ftlTestRelayIP,
	}, " ")

	// 1. Lifecycle events from the host (§11.3), the network facts with
	//    the link's resolvers, and engine log lines that carry secrets.
	for _, ev := range []string{
		`{"kind":"process_start","exit":{"reason":"low_memory","status":0,"at":"2026-12-13T08:00:00.000Z"},"vpn_wanted":true,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F","low_ram":true}`,
		`{"kind":"vpn","what":"start","gen":3,"origin":"stay_on","why":"restore","retry":0}`,
		`{"kind":"vpn","what":"consent_blocked","gen":0,"origin":"user","why":"fast_return","retry":0,"elapsed_ms":180,"other_vpn":true}`,
		`{"kind":"watchdog","decision":"restart","why":"start"}`,
		`{"kind":"power","power_save":false,"idle":false,"battery_exempt":true,"data_saver":"disabled","always_on":null,"lockdown":null,"charging":true,"battery_pct":41}`,
		`{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":true,"sim_mccmnc":"43211","sim_operator":"MCI","net_operator":"IR-MCI","dns":["` + ftlLinkDNS4 + `","` + ftlLinkDNS6 + `"],"private_dns":"strict","private_dns_name":"` + ftlPrivateDNS + `"}`,
	} {
		if n, err := FieldTestEvent(ev); n != 0 || err != nil {
			t.Fatalf("premise: event refused (%d %v): %s", n, err, ev)
		}
	}
	if n, _ := FieldTestEvent(`{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":true,"sim_mccmnc":"43211","sim_operator":"MCI","net_operator":"IR","dns":["` + ftlRelayIP + `"],"private_dns_name":"` + ftlRelayHost + `"}`); n != 0 {
		t.Logf("a net event naming the relay was refused (%d): fine", n)
	}
	engine.LogInfo("ftl info " + secretLine)
	engine.LogError("ftl error " + secretLine)
	engine.LogInfo("ftl recovery words " + ftlRecovery)
	// An export error as a dial reads (Scrub makes it <host>/<addr>): the
	// pass_failed bundle's diagnostics carry it.
	noteExportError("engine_subscription_list", fmt.Errorf("ftl export: dial tcp %s:%d (%s, sni %s, test relay %s): i/o timeout",
		ftlRelayIP, ftlRelayPort, ftlRelayHost, ftlCover1, ftlTestRelay))

	// 2. A failed pass: every relay-facing error names the relay.
	dial := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP(ftlRelayIP), Port: ftlRelayPort}, Err: context.DeadlineExceeded}
	ar.fail("r1", failedProof(fmt.Errorf("reality %s sni %s pbk=%s sid=%s: reality short id %s rejected: %w", ftlRelayHost, ftlCover1, ftlPBK, ftlSID, ftlSID, dial), diagnostics.PhaseHandshake, false, true))
	ar.fail("r2", failedProof(fmt.Errorf("ws handshake wss://%s%s (host %s, uuid %s): read: connection reset by peer", ftlCDNHost, ftlWSPath, ftlCDNHost, ftlUUID2), diagnostics.PhaseHandshake, false, true))
	// r3: the credentials bare, with no key= prefix a shape rule knows,
	// and the relay's IDN name (Repair 1, SEC-2): only the deny set
	// built from the held profile can catch these.
	ar.fail("r3", failedProof(fmt.Errorf("naive auth failed for %s with %s; dial %s failed: connection refused", ftlUser, ftlPassword, ftlIDNHost), diagnostics.PhaseReach, false, true))
	ar.fail("t1", failedProof(fmt.Errorf("dial tcp %s:%d (%s): i/o timeout", ftlTestRelayIP, ftlRelayPort+1, ftlTestRelay), diagnostics.PhaseReach, false, true))
	res := ar.connectAuto()
	if res.Connected {
		t.Fatalf("premise: the pass carried: %+v", res)
	}
	ftlWaitTrigger(t, c, "pass_failed")
	// Then one with every secret in it: what Scrub leaves (sid=…, a
	// recovery phrase) fails §3.5 rule 2, so later bundles drop the
	// diagnostics whole (cut.diagnostics) rather than carry it.
	noteExportError("engine_subscription_list", errors.New("ftl export "+secretLine+" "+ftlRecovery))

	// 3. A ladder walk (the engine's own, after the failure).
	fieldTestLadder(refresh.LadderEvent{At: time.Now(), RelayPackID: ftlDailyPack, Kind: "failure", Classes: map[string]string{"google": "ok", "github": "reset"}})
	fieldTestLadder(refresh.LadderEvent{At: time.Now(), RelayPackID: ftlDailyPack, Kind: "failure", Elapsed: 4200 * time.Millisecond,
		Classes: map[string]string{"google": "ok", "github": "reset", "dns": "timeout"}, GoogleConns: 1, End: true})
	fieldTestRecoveryDone("looking", "nothing")

	// 4. A network test with its test block (§3.9), against the Test
	//    relay, with secrets in every free string the run can write.
	rep := ftlProbeReport(t, secretLine)
	fieldTestQuiesce()
	fieldTestLogLine("ftl step C2 " + secretLine)
	fieldTestLogLine("ftl step words " + ftlRecovery)
	saveFieldProbeJSON(c.store, fieldProbeResultPrefix+"wifi", storedResult{At: time.Now().Unix(), NetKind: "wifi",
		ReportTo: fieldreport.EncodeAddress(tpub), Report: rep})
	fieldTestNetTestDone(rep, "wifi")
	ftNetTestEnd.Store(time.Now().Add(-time.Minute).UnixNano())
	ftlWaitTrigger(t, c, "network_test")

	// 5. An upload attempt: the recovery-window slot, through a dialer
	//    that refuses (no network is reached).
	refresh.SetRecoveryWindow(true)
	ctx, cancel := context.WithCancel(context.Background())
	c.fieldTestRecoverySlot(recoverTicket{ctx: ctx, base: ctx, trigger: RecoverTriggerFailure}, []refresh.RelayPackResult{{GoogleConns: 1}})
	cancel()
	refresh.SetRecoveryWindow(false)
	waitFor(t, "the upload attempt is recorded", func() bool { return s.Status().LastTry != "" })

	// 6. A carried pass after the failure (reconnected), then the
	//    person's button: the full bundle queued, the short one armored.
	ar.carry("r1")
	ar.carry("r2")
	ar.carry("r3")
	ar.carry("t1")
	for _, id := range []string{"r1", "r2", "r3", "t1"} {
		c.pm.Forgive(id)
	}
	ftPassEnd.Store(0)
	if res := ar.connectAuto(); !res.Connected {
		t.Fatalf("premise: the second pass did not carry: %+v", res)
	}
	ftlWaitTrigger(t, c, "reconnected")
	time.Sleep(100 * time.Millisecond) // let the recorder take the last hand-offs
	body, err := FieldTestReport("person")
	if err != nil {
		t.Fatal(err)
	}
	var pr struct {
		Armor   string `json:"armor"`
		Chunks  int    `json:"chunks"`
		Queued  bool   `json:"queued"`
		Refused string `json:"refused"`
	}
	if err := json.Unmarshal([]byte(body), &pr); err != nil || pr.Armor == "" || !pr.Queued {
		t.Fatalf("premise: the person's report: %s %v", body, err)
	}

	// Open everything.
	type out struct {
		name string
		b    *ftr.Bundle
	}
	var outs []out
	keys, _ := c.store.ListSecretKeys(fieldtest.KeyOutPrefix)
	for _, k := range keys {
		raw, err := c.store.GetSecret(k)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Trigger string `json:"trigger"`
			Sealed  []byte `json:"sealed"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		for _, p := range planted {
			if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(p)) {
				t.Errorf("the outbox entry %s carries %q outside the seal", k, p)
			}
		}
		_, b, err := ftr.Open(v.Sealed, priv)
		if err != nil || b == nil {
			t.Fatalf("open %s: %v", k, err)
		}
		outs = append(outs, out{"full-" + b.Trigger, b})
	}
	chunks, err := ftr.Dearmor(pr.Armor)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := ftr.JoinParts(chunks)
	if err != nil {
		t.Fatal(err)
	}
	_, short, err := ftr.Open(sealed, priv)
	if err != nil || short == nil || !short.Short {
		t.Fatalf("open the armor: %v", err)
	}
	outs = append(outs, out{"short-person", short})
	sort.Slice(outs, func(i, j int) bool { return outs[i].name < outs[j].name })

	// Premises: the bundles hold what this test fed in, so an empty
	// bundle cannot pass.
	have := map[string]*ftr.Bundle{}
	for _, o := range outs {
		have[o.name] = o.b
	}
	for _, want := range []string{"full-restart", "full-pass_failed", "full-network_test", "full-reconnected", "full-person", "short-person"} {
		if have[want] == nil {
			t.Fatalf("premise: no %s bundle (have %v)", want, func() []string {
				var n []string
				for _, o := range outs {
					n = append(n, o.name)
				}
				return n
			}())
		}
	}
	full := have["full-person"]
	lifeKinds := map[string]bool{}
	for _, l := range full.Life {
		lifeKinds[l.Kind] = true
	}
	for _, k := range []string{"process_start", "vpn", "watchdog", "power", "test_mode", "recovery"} {
		if !lifeKinds[k] {
			t.Errorf("premise: the person's bundle has no life entry %q (%v)", k, lifeKinds)
		}
	}
	if len(full.Passes) < 2 || len(full.Passes[0].Tries) == 0 {
		t.Errorf("premise: passes: %+v", full.Passes)
	}
	if len(full.Ladder) == 0 || len(full.Uploads) == 0 || len(full.Log) == 0 {
		t.Errorf("premise: ladder %d, uploads %d, log %d", len(full.Ladder), len(full.Uploads), len(full.Log))
	}
	if pf := have["full-pass_failed"]; string(pf.Diagnostics) == "null" || len(pf.Diagnostics) == 0 || pf.Cut.Diagnostics {
		t.Error("premise: the pass_failed bundle carries no diagnostics")
	} else if !strings.Contains(string(pf.Diagnostics), "ftl export") {
		t.Error("premise: the planted export error is not in the pass_failed bundle's diagnostics")
	}
	if string(full.Diagnostics) != "null" || !full.Cut.Diagnostics {
		t.Errorf("premise: the person's bundle kept diagnostics that hold an unscrubbed secret (cut %v)", full.Cut.Diagnostics)
	}
	nt := have["full-network_test"]
	if nt.Probe == nil || nt.Probe.Test == nil || nt.Probe.Test.Trace == nil || nt.Probe.Test.RelayHellos == 0 {
		t.Fatalf("premise: the network_test bundle has no test block: %+v", nt.Probe)
	}
	if nt.Probe.Test.Trace.IP != ftlTesterIP {
		t.Errorf("premise: the trace IP is %q, want the tester's %q", nt.Probe.Test.Trace.IP, ftlTesterIP)
	}
	sawTesterIP, sawResolver := false, false
	for _, n := range full.Networks {
		if n.PublicIP == ftlTesterIP {
			sawTesterIP = true
		}
		for _, d := range n.DNSServers {
			if d == ftlLinkDNS4 {
				sawResolver = true
			}
		}
	}
	if !sawTesterIP || !sawResolver {
		t.Errorf("premise: the tester's public IP (%v) or link resolver (%v) is missing from networks", sawTesterIP, sawResolver)
	}
	if short.Probe == nil || short.Probe.Test != nil || len(short.Probe.Probes) != 0 {
		t.Errorf("premise: the short bundle's probe: %+v", short.Probe)
	}

	allowedIPs := ftlAllowedIPs(t)
	var written []string
	for _, o := range outs {
		js, err := json.MarshalIndent(o.b, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		low := strings.ToLower(string(js))
		for _, p := range planted {
			if strings.Contains(low, strings.ToLower(p)) {
				t.Errorf("%s carries %q", o.name, p)
			}
		}
		// The same rules the Publisher's opener runs, with the planted
		// values as the deny set (an independent deny set from the
		// engine's).
		if err := o.b.Validate(planted); err != nil {
			t.Errorf("%s fails Validate with the planted deny set: %v", o.name, err)
		}
		// Every address: in a named field, and one of the tester's own.
		var tree any
		if err := json.Unmarshal(js, &tree); err != nil {
			t.Fatal(err)
		}
		ftlWalk(tree, "", func(path, s string) {
			gp := reFTLIndex.ReplaceAllString(path, "[]")
			for _, ip := range append(reFTLIPv4.FindAllString(s, -1), reFTLIPv6.FindAllString(s, -1)...) {
				if !ftlAllowedPaths[gp] {
					t.Errorf("%s: an address %q at %s, which is not a named address field", o.name, ip, path)
					continue
				}
				if !allowedIPs[ip] {
					t.Errorf("%s: the address %q at %s is not the tester's own", o.name, ip, path)
				}
			}
		})
		if dir := os.Getenv("DAAL_FT_REPORT_OUT"); dir != "" {
			f := filepath.Join(dir, o.name+".json")
			ftlWrite(t, f, append(js, '\n'))
			written = append(written, f)
		}
	}
	for _, p := range planted {
		if strings.Contains(strings.ToLower(pr.Armor), strings.ToLower(p)) {
			t.Errorf("the armor carries %q", p)
		}
	}
	if dir := os.Getenv("DAAL_FT_REPORT_OUT"); dir != "" {
		ftlWrite(t, filepath.Join(dir, "armor.txt"), []byte(pr.Armor+"\n"))
		ftlWrite(t, filepath.Join(dir, "planted.txt"), []byte(strings.Join(planted, "\n")+"\n"))
		var ips []string
		for ip := range allowedIPs {
			ips = append(ips, ip)
		}
		sort.Strings(ips)
		ftlWrite(t, filepath.Join(dir, "allowed-addresses.txt"), []byte(strings.Join(ips, "\n")+"\n"))
		ftlWrite(t, filepath.Join(dir, "bundles.txt"), []byte(strings.Join(written, "\n")+"\n"))
	}
	if t.Failed() {
		js, _ := json.MarshalIndent(full, "", " ")
		t.Logf("the person's bundle: %s", js)
	}
}

// ftlSetRow gives a route its pack id and engine config.
func ftlSetRow(t *testing.T, c *Core, id, pack, cfg string) {
	t.Helper()
	row, err := c.store.GetRoute(id)
	if err != nil {
		t.Fatal(err)
	}
	row.RelayPackID = pack
	row.FamilySpecificConfigJSON = cfg
	if err := c.store.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
}

// ftlStandbyKey is a standby key for the planted standby address.
func ftlStandbyKey(t *testing.T) bundle.StandbyKeyBytes {
	t.Helper()
	var k bundle.StandbyKeyBytes
	copy(k[:], bytes.Repeat([]byte{0x3d}, len(k)-4))
	copy(k[len(k)-4:], net.ParseIP(ftlStandbyIP).To4())
	return k
}

// ftlProbeReport is the sample v2 report with its test block, carrying
// the tester's own addresses in the named fields and secrets in every
// free string the run can write.
func ftlProbeReport(t *testing.T, secret string) *fieldreport.Report {
	t.Helper()
	raw, err := os.ReadFile(ftlSamplePath)
	if err != nil {
		t.Fatal(err)
	}
	r, err := fieldreport.Parse(raw)
	if err != nil {
		t.Fatalf("the sample report: %v", err)
	}
	if r.Test == nil || r.Test.Trace == nil {
		t.Fatal("premise: the sample report has no test block")
	}
	r.Notes = ftr.Cap("note "+secret, fieldreport.MaxNotes)
	r.Test.Trace.IP = ftlTesterIP
	r.Test.Resolvers = []string{ftlLinkDNS4, ftlLinkDNS6}
	if r.Test.RelayHellos == 0 {
		r.Test.RelayHellos = 4
	}
	r.Test.Log = append(r.Test.Log, ftr.Cap("C2 "+secret, 200), ftr.Cap("C3 "+ftlRelayIP+fmt.Sprintf(":%d", ftlRelayPort)+" "+ftlCover1, 200))
	for i := range r.Test.Probes {
		p := &r.Test.Probes[i]
		if p.Obs != nil {
			p.Obs.Msg = ftr.Cap(fmt.Sprintf("dial tcp %s:%d sni %s", ftlTestRelayIP, ftlRelayPort+1, ftlCover2), 160)
		}
		if strings.HasPrefix(p.ID, "A") && p.ID != "A6" && p.Resolver != "" {
			p.Resolver = ftlLinkDNS4 + ":53"
		}
	}
	return r
}

// ftlAllowedIPs: the tester's public IP, the link resolvers, the
// private DNS name, and every address (or name) the sample's Stage A
// answers and resolvers hold (public names and public resolvers of the
// target list).
func ftlAllowedIPs(t *testing.T) map[string]bool {
	t.Helper()
	ok := map[string]bool{ftlTesterIP: true, ftlLinkDNS4: true, ftlLinkDNS6: true, ftlPrivateDNS: true}
	raw, err := os.ReadFile(ftlSamplePath)
	if err != nil {
		t.Fatal(err)
	}
	r, err := fieldreport.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range r.Test.Probes {
		for _, a := range p.Answers {
			ok[a] = true
		}
		if h, _, err := net.SplitHostPort(p.Resolver); err == nil {
			ok[h] = true
		}
	}
	for _, bad := range []string{ftlRelayIP, ftlRelayIPv6, ftlTestRelayIP, ftlStandbyIP} {
		if ok[bad] {
			t.Fatalf("premise: the sample report holds the planted relay address %s", bad)
		}
	}
	return ok
}

// ftlWaitTrigger waits until the outbox holds a report of trigger.
func ftlWaitTrigger(t *testing.T, c *Core, trigger string) {
	t.Helper()
	waitFor(t, "a queued "+trigger+" report", func() bool {
		keys, _ := c.store.ListSecretKeys(fieldtest.KeyOutPrefix)
		for _, k := range keys {
			raw, err := c.store.GetSecret(k)
			if err != nil {
				continue
			}
			var v struct {
				Trigger string `json:"trigger"`
			}
			if json.Unmarshal(raw, &v) == nil && v.Trigger == trigger {
				return true
			}
		}
		return false
	})
}

// ftlWalk calls f for every string in a JSON tree, with its path.
func ftlWalk(v any, path string, f func(path, s string)) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			p := k
			if path != "" {
				p = path + "." + k
			}
			ftlWalk(e, p, f)
		}
	case []any:
		for i, e := range x {
			ftlWalk(e, fmt.Sprintf("%s[%d]", path, i), f)
		}
	case string:
		f(path, x)
	}
}

func ftlWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
