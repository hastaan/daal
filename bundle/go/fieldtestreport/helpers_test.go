package fieldtestreport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"daal/bundle-go/envelope"
	"daal/bundle-go/fieldreport"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", "..", rel)
}

// sampleV2 is the shipped v2 sample report.
func sampleV2(t *testing.T) *fieldreport.Report {
	t.Helper()
	raw, err := os.ReadFile(repoFile(t, "test-rigs/field-probe/sample-report-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := fieldreport.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func bp(b bool) *bool { return &b }
func ip(i int) *int   { return &i }

var t0 = time.Date(2026, 12, 13, 10, 4, 5, 123e6, time.UTC)

func at(sec int) string { return Time(t0.Add(time.Duration(sec) * time.Second)) }

// sampleBundle is a full bundle with every section filled the way the
// engine would fill it on a test phone.
func sampleBundle(t *testing.T) *Bundle {
	t.Helper()
	b := &Bundle{
		Kind: Kind, V: Version, ReportID: "0123456789abcdef", Seq: 7, Trigger: "pass_failed",
		MadeAt: at(600), Short: false, Until: "2027-02-10",
		Tester:  Tester{SlotRef: "a1b2c3d4"},
		App:     App{Version: "0.3.0", Commit: "676b630-ft", Engine: "daal-core-0.9.0+v3-share", Build: "fieldtest"},
		Device:  Device{Platform: "android", SDK: 31, Release: "12", Maker: "samsung", Model: "SM-A125F", LowRAM: bp(true)},
		Dropped: Dropped{Reports: 1, Parts: 3},
		Networks: []Net{
			{At: at(0), Src: "host", Kind: "cellular", Validated: bp(false), Metered: bp(true), NetRef: "0badf00d",
				SimMCCMNC: "43211", SimOperator: "MCI", NetOperator: "IR-MCI", Roaming: bp(false),
				DNSServers: []string{"10.10.34.34", "2001:db8::53"}, PrivateDNS: "opportunistic",
				PrivateDNSName: "", IPv6: bp(true), Captive: nil},
			{At: at(30), Src: "trace", Kind: "cellular", NetRef: "0badf00d", DNSServers: []string{},
				PrivateDNS: "unknown", PublicIP: "5.200.1.2", Colo: "FRA", Loc: "IR"},
			{At: at(40), Src: "host", Kind: "wifi", Validated: bp(true), NetRef: "12345678",
				DNSServers: []string{"192.168.1.1"}, PrivateDNS: "strict", PrivateDNSName: "dns.example.net"},
		},
		Passes: []Pass{{N: 41, Start: at(100), DurMs: 9100, Origin: "auto", Verdict: "all_failed", Candidates: 2,
			NetRef: "0badf00d", AfterNetTest: true, Tries: []Try{
				{Route: "rA", PackRef: PackRef("rp-001"), Family: "vless-reality", Relay: 1, Variant: "split",
					Why: "first", Result: "failed", Category: "tcp_reset", Refined: "reset_injected_likely",
					RacedWith: "rB", OffMs: 0, TookMs: 4000, SetupMs: 20, Phase: "handshake", Stop: "reset",
					Progress: true, TLS: true, DialMs: 120, ConnectMs: 340, FastReset: true,
					Msg: "connection reset by peer"},
				{Route: RouteRef("rp-0123456789abcdef-rB"), PackRef: PackRef("rp-001"), Family: "hysteria2", Relay: 1,
					Variant: "n:2", Result: "failed", Category: "udp_unavailable", Phase: "reach", Stop: "timeout",
					UDP: true, TookMs: 5000, NoEgress: true, Msg: "<addr> timeout"},
			}},
			{N: 42, Start: at(200), DurMs: 1, Origin: "auto", Verdict: "no_routes", NetRef: "0badf00d"},
		},
		Ladder: []Walk{{At: at(300), Trigger: "failure", PackRef: PackRef("rp-001"), ElapsedMs: 31000,
			Classes: map[string]string{"github": "blocked", "google": "ok"}, GoogleConns: 1, StandbyAccepted: 0}},
		Life: []Life{
			{At: at(-60), Kind: LifeKindProcessStart, ProcessStart: &LifeProcessStart{
				Exit: Exit{Reason: "low_memory", Status: 0, At: at(-120)}, VPNWanted: true, SDK: 31, Release: "12",
				Maker: "samsung", Model: "SM-A125F", LowRAM: bp(true)}},
			{At: at(-59), Kind: LifeKindEngineInit},
			{At: at(-58), Kind: LifeKindVPN, VPN: &LifeVPN{What: "start", Gen: 3, Origin: "stay_on", Why: "boot", Retry: 0}},
			{At: at(-57), Kind: LifeKindWatchdog, Watchdog: &LifeWatchdog{Decision: "restart", Why: "not_running"}},
			{At: at(-56), Kind: LifeKindPower, Power: &LifePower{PowerSave: true, DataSaver: "disabled",
				AlwaysOn: bp(false), BatteryPct: ip(41)}},
			{At: at(-55), Kind: LifeKindTestMode, TestMode: &LifeTestMode{On: true, Why: "member"}},
			{At: at(-54), Kind: LifeKindRecovery, Recovery: &LifeRecovery{State: "walking", Outcome: "nothing"}},
			{At: at(-53), Kind: LifeKindBundleRefused, BundleRefused: &LifeBundleRefused{Path: "passes[3].tries[0].family"}},
			{At: at(-52), Kind: LifeKindOutboxDropped, OutboxDropped: &LifeOutboxDropped{Reports: 2, Why: "full"}},
			{At: at(-51), Kind: LifeKindEngineShutdown},
		},
		Uploads: []Upload{
			{At: at(400), Path: "direct", NetKind: "cellular", Validated: bp(false), Conns: 2,
				Front: Leg{Dial: "ok", DialMs: 90, TLS: "reset", TLSMs: 200, Redirect: "none", Ms: 300},
				Plain: &Leg{Dial: "timeout", DialMs: 10000, Redirect: "none", Ms: 10000}, Answer: "network", TotalMs: 10400},
			{At: at(500), Path: "skipped", Why: "tunnel_required", NetKind: "cellular", Front: Leg{Redirect: "none"}},
		},
		NetMem:      []NetMem{{NetRef: "0badf00d", Route: "rA", OK: 3, Fails: 9, LastCat: "tcp_reset", Cooling: true}},
		Diagnostics: json.RawMessage(`{"engine_version":"daal-core-0.9.0","routes":2,"last_error":"tcp_reset"}`),
		Log: []LogLine{{T: at(101), E: false, M: "connect pass 41: 2 candidates"},
			{T: at(110), E: true, M: "pass 41: all failed"}},
	}
	return b
}

// sampleShort is the short form of a person bundle.
func sampleShort(t *testing.T) *Bundle {
	b := sampleBundle(t)
	b.Short, b.Trigger = true, "person"
	b.Networks = b.Networks[:2]
	b.Passes = b.Passes[:1]
	b.Ladder, b.NetMem, b.Log = nil, nil, nil
	b.Life = b.Life[:3]
	b.Diagnostics = nil
	p := sampleV2(t)
	p.Probes = []fieldreport.Probe{}
	b.Probe = p
	return b
}

// testKey is a fresh report key pair and its address.
func testKey(t *testing.T) (priv [32]byte, addr string) {
	t.Helper()
	pub, priv, err := envelope.NewReportKey()
	if err != nil {
		t.Fatal(err)
	}
	return priv, fieldreport.EncodeAddress(pub)
}
