// Package fieldtestreport is the field-test report bundle
// `daal-fieldtest-v1` (specs/field-test-v1.md §3, §3.8, §4.4, §8): its
// types, its strict parse, its validation (schema, secret shapes,
// addresses outside the named fields, the deny set), the truncation
// cuts, the gzip frame and sealing to the publisher's field-test report
// key, the upload parts and the armored text for messengers.
//
// It lives in bundle-go because both sides need it: core/fieldtest
// builds and seals bundles on a TEST phone, and the publisher's opener
// (`daal-deploy report-open`, the wizard's inbox) decrypts and validates
// them. Neither side trusts the other's bytes: Validate runs on the phone
// before sealing AND on the Publisher after opening.
//
// CONSTRUCTION RULE. A bundle is built only from the structs below,
// field by field. Nothing copies a route row, a profile, an observation
// or a host-facts struct wholesale. Relay addresses, ports and cover
// names appear only as a relay index, a route ref or a pack ref (§3.4).
// A test phone may carry the tester's OWN network details (public IP,
// DNS servers, SIM operator), but only in the named fields of §3.5 rule 3.
//
// age gives confidentiality and integrity against everyone without the
// report key, and NO sender authentication: anybody who knows the
// field-test report address can make a bundle that opens. The opener
// treats every bundle as untrusted input.
package fieldtestreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"daal/bundle-go/fieldreport"
)

// Kind is the bundle's `kind`.
const Kind = "daal-fieldtest-v1"

// Version is the bundle's `v`.
const Version = 1

// Sizes (specs/field-test-v1.md §3.8, §4.3, §4.4, §8).
const (
	// MaxPlain caps a full bundle's JSON before gzip, and the gunzip on open.
	MaxPlain = 2 << 20
	// MaxPlainShort caps a short bundle's JSON.
	MaxPlainShort = 64 << 10
	// MaxSealed caps a sealed bundle (the wizard's MAX_REPORT_BYTES).
	MaxSealed = 256 << 10
	// PadFull and PadShort are the frame padding granularities.
	PadFull  = 4 << 10
	PadShort = 1 << 10
	// MaxDiagnostics caps the embedded diagnostics object.
	MaxDiagnostics = 64 << 10
	// PartMax is the largest upload part (sealed bytes).
	PartMax = 32 << 10
	// MaxParts is the most parts one sealed bundle splits into.
	MaxParts = 8
	// ArmorChunkChars is the most base32 characters of one armor chunk
	// (line breaks not counted): one messenger message.
	ArmorChunkChars = 3500
	// MaxArmorChunks is the most chunks one armored report has.
	MaxArmorChunks = 4
	// ArmorPayloadMax is the most sealed-stream bytes one chunk carries.
	ArmorPayloadMax = 2176
	// MaxShortSealed is the largest sealed file the armor can carry.
	MaxShortSealed = MaxArmorChunks*ArmorPayloadMax + 6
)

// Array caps (§3.2) for full and short bundles.
const (
	MaxNetworks = 200
	MaxPasses   = 200
	MaxLadder   = 200
	MaxLife     = 300
	MaxUploads  = 200
	MaxNetMem   = 100
	MaxLog      = 2000
	MaxTries    = 24

	MaxShortNetworks = 5
	MaxShortPasses   = 3
	MaxShortLife     = 20
	MaxShortUploads  = 5
)

// String caps (Unicode characters).
const (
	MaxMsg     = 160
	MaxLogLine = 300
)

// Markers: valid values of every string field that is not a closed
// word/enum, a time, a ref8 or a date. "=held" replaces an exact deny-set
// match in a named address field; "=withheld" replaces any value that
// failed §3.5 rules 2–4 (Sanitize).
const (
	MarkerHeld     = "=held"
	MarkerWithheld = "=withheld"
)

// ErrInvalid wraps every parse and validation failure. Its text never
// quotes a value.
var ErrInvalid = errors.New("fieldtestreport: not a valid daal-fieldtest-v1 bundle")

// Bundle is one report (§3.2), member for member.
type Bundle struct {
	Kind        string              `json:"kind"`
	V           int                 `json:"v"`
	ReportID    string              `json:"report_id"`
	Seq         int                 `json:"seq"`
	Trigger     string              `json:"trigger"`
	MadeAt      string              `json:"made_at"`
	Short       bool                `json:"short"`
	Until       string              `json:"until"`
	Tester      Tester              `json:"tester"`
	App         App                 `json:"app"`
	Device      Device              `json:"device"`
	Dropped     Dropped             `json:"dropped"`
	Cut         Cut                 `json:"cut"`
	Networks    []Net               `json:"networks"`
	Passes      []Pass              `json:"passes"`
	Ladder      []Walk              `json:"ladder"`
	Life        []Life              `json:"life"`
	Uploads     []Upload            `json:"uploads"`
	NetMem      []NetMem            `json:"netmem"`
	Diagnostics json.RawMessage     `json:"diagnostics"` // an object, or null
	Probe       *fieldreport.Report `json:"probe"`       // the v2 report, or null
	Log         []LogLine           `json:"log"`
}

// Tester names the slot without naming it: the first 8 hex of
// bundle.FieldTestSlotRef(slot).
type Tester struct {
	SlotRef string `json:"slot_ref"`
}

// App is the build that made the report (§3.3).
type App struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Engine  string `json:"engine"`
	Build   string `json:"build"` // always "fieldtest"
}

// Device is from the last process_start event (§3.3).
type Device struct {
	Platform string `json:"platform"`
	SDK      int    `json:"sdk"`
	Release  string `json:"release"`
	Maker    string `json:"maker"`
	Model    string `json:"model"`
	LowRAM   *bool  `json:"low_ram"`
}

// Dropped counts what the outbox dropped since the last delivered report.
type Dropped struct {
	Reports int `json:"reports"`
	Parts   int `json:"parts"`
}

// Cut is the truncation record (§3.4).
type Cut struct {
	Log         int  `json:"log"`
	Passes      int  `json:"passes"`
	Networks    int  `json:"networks"`
	Life        int  `json:"life"`
	Diagnostics bool `json:"diagnostics"`
	ProbeLog    bool `json:"probe_log"`
	Curve       bool `json:"curve"`
}

// Net is one host-facts snapshot (src "host") or one trace row (src
// "trace"; the only rows with public_ip, colo, loc).
type Net struct {
	At             string   `json:"at"`
	Src            string   `json:"src"`
	Kind           string   `json:"kind"`
	Validated      *bool    `json:"validated"`
	Metered        *bool    `json:"metered"`
	NetRef         string   `json:"net_ref"`
	SimMCCMNC      string   `json:"sim_mccmnc"`
	SimOperator    string   `json:"sim_operator"`
	NetOperator    string   `json:"net_operator"`
	Roaming        *bool    `json:"roaming"`
	DNSServers     []string `json:"dns_servers"`
	PrivateDNS     string   `json:"private_dns"`
	PrivateDNSName string   `json:"private_dns_name"`
	IPv6           *bool    `json:"ipv6"`
	Captive        *bool    `json:"captive"`
	PublicIP       string   `json:"public_ip"`
	Colo           string   `json:"colo"`
	Loc            string   `json:"loc"`
	// OtherVPN: another app's VPN was up (host rows from a phone that
	// says; yes or no, never its name). Absent when not said.
	OtherVPN *bool `json:"other_vpn,omitempty"`
}

// Pass is one connect pass, recorded at its end.
type Pass struct {
	N       int    `json:"n"`
	Start   string `json:"start"`
	DurMs   int    `json:"dur_ms"`
	Origin  string `json:"origin"`
	Verdict string `json:"verdict"`
	// Derived: when Verdict is looking_for_address (the engine's walk
	// for a new address began), the verdict the pass itself came to —
	// the one the walk gives back if it finds nothing. Absent otherwise
	// (the one optional member of a pass: an old bundle has none).
	Derived      string `json:"derived,omitempty"`
	Candidates   int    `json:"candidates"`
	NetRef       string `json:"net_ref"`
	AfterNetTest bool   `json:"after_net_test"`
	Tries        []Try  `json:"tries"`
}

// Try is one candidate of a pass, field by field from AutoTried and the
// observation (never its host, port or name; §3.4 relay index instead).
type Try struct {
	Route      string `json:"route"`
	PackRef    string `json:"pack_ref"`
	Family     string `json:"family"`
	Relay      int    `json:"relay"`
	Variant    string `json:"variant"`
	Why        string `json:"why"`
	Result     string `json:"result"`
	Category   string `json:"category"`
	Refined    string `json:"refined"`
	Refused    string `json:"refused"`
	RacedWith  string `json:"raced_with"`
	SideOnly   bool   `json:"side_only"`
	OffMs      int    `json:"off_ms"`
	TookMs     int    `json:"took_ms"`
	SetupMs    int    `json:"setup_ms"`
	Phase      string `json:"phase"`
	Stop       string `json:"stop"`
	Progress   bool   `json:"progress"`
	UDP        bool   `json:"udp"`
	TLS        bool   `json:"tls"`
	DialMs     int    `json:"dial_ms"`
	ConnectMs  int    `json:"connect_ms"`
	FastReset  bool   `json:"fast_reset"`
	ServerStop bool   `json:"server_stop"`
	NoEgress   bool   `json:"no_egress"`
	Msg        string `json:"msg"`
}

// Walk is one update-ladder or freshness walk.
type Walk struct {
	At              string            `json:"at"`
	Trigger         string            `json:"trigger"`
	PackRef         string            `json:"pack_ref"`
	ViaTunnel       bool              `json:"via_tunnel"`
	ElapsedMs       int               `json:"elapsed_ms"`
	Classes         map[string]string `json:"classes"`
	GoogleConns     int               `json:"google_conns"`
	Applied         bool              `json:"applied"`
	StandbyAccepted int               `json:"standby_accepted"`
}

// Upload is one uploader attempt or skip decision (§5.5).
type Upload struct {
	At        string `json:"at"`
	Path      string `json:"path"`
	Why       string `json:"why"`
	NetKind   string `json:"net_kind"`
	Validated *bool  `json:"validated"`
	Conns     int    `json:"conns"`
	Front     Leg    `json:"front"`
	Plain     *Leg   `json:"plain"`
	PartsSent int    `json:"parts_sent"`
	PartsOK   int    `json:"parts_ok"`
	Bytes     int    `json:"bytes"`
	Answer    string `json:"answer"`
	TotalMs   int    `json:"total_ms"`
}

// Leg is one connection of an upload attempt. Dial "" means no dial
// was made (a skipped record).
type Leg struct {
	Dial     string `json:"dial"`
	DialMs   int    `json:"dial_ms"`
	TLS      string `json:"tls"`
	TLSMs    int    `json:"tls_ms"`
	HTTP     int    `json:"http"`
	Redirect string `json:"redirect"`
	Ms       int    `json:"ms"`
}

// NetMem is one network-memory entry: counts, no times.
type NetMem struct {
	NetRef  string `json:"net_ref"`
	Route   string `json:"route"`
	OK      int    `json:"ok"`
	Fails   int    `json:"fails"`
	LastCat string `json:"last_cat"`
	Cooling bool   `json:"cooling"`
}

// LogLine is one engine log line, scrubbed.
type LogLine struct {
	T string `json:"t"`
	E bool   `json:"e"`
	M string `json:"m"`
}

// ---- life ---------------------------------------------------------------

// Life kinds.
const (
	LifeKindProcessStart   = "process_start"
	LifeKindVPN            = "vpn"
	LifeKindWatchdog       = "watchdog"
	LifeKindPower          = "power"
	LifeKindEngineInit     = "engine_init"
	LifeKindEngineShutdown = "engine_shutdown"
	LifeKindTestMode       = "test_mode"
	LifeKindRecovery       = "recovery"
	LifeKindBundleRefused  = "bundle_refused"
	LifeKindOutboxDropped  = "outbox_dropped"
)

// Life is one lifecycle entry: `at`, `kind`, and exactly the fields of
// its kind (one of the pointers below is set, matching Kind; none for
// engine_init and engine_shutdown). On the wire the kind fields are
// flat beside at and kind.
type Life struct {
	At            string
	Kind          string
	ProcessStart  *LifeProcessStart
	VPN           *LifeVPN
	Watchdog      *LifeWatchdog
	Power         *LifePower
	TestMode      *LifeTestMode
	Recovery      *LifeRecovery
	BundleRefused *LifeBundleRefused
	OutboxDropped *LifeOutboxDropped
}

// Exit is a process exit record. At is "" and Status 0 when the
// platform gave none (Android < 11: reason "unknown").
type Exit struct {
	Reason string `json:"reason"`
	Status int    `json:"status"`
	At     string `json:"at"`
}

// LifeProcessStart is a process_start event (§11.3).
type LifeProcessStart struct {
	Exit       Exit   `json:"exit"`
	VPNWanted  bool   `json:"vpn_wanted"`
	VPNRunning bool   `json:"vpn_running"`
	SDK        int    `json:"sdk"`
	Release    string `json:"release"`
	Maker      string `json:"maker"`
	Model      string `json:"model"`
	LowRAM     *bool  `json:"low_ram"`
}

// LifeVPN is a vpn event: the VPN service's steps, or the plugin's VPN
// permission step (consent_*, start_failed), which alone carries
// ElapsedMS (asking to answer) and OtherVPN (another app's VPN up; yes
// or no, never its name). Both are absent from the wire when nil, so a
// bundle from an older phone still parses.
type LifeVPN struct {
	What      string `json:"what"`
	Gen       int    `json:"gen"`
	Origin    string `json:"origin"`
	Why       string `json:"why"`
	Retry     int    `json:"retry"`
	ElapsedMS *int   `json:"elapsed_ms,omitempty"`
	OtherVPN  *bool  `json:"other_vpn,omitempty"`
}

// LifeWatchdog is a watchdog event.
type LifeWatchdog struct {
	Decision string `json:"decision"`
	Why      string `json:"why"`
}

// LifePower is a power event.
type LifePower struct {
	PowerSave     bool   `json:"power_save"`
	Idle          bool   `json:"idle"`
	BatteryExempt bool   `json:"battery_exempt"`
	DataSaver     string `json:"data_saver"`
	AlwaysOn      *bool  `json:"always_on"`
	Lockdown      *bool  `json:"lockdown"`
	Charging      *bool  `json:"charging"`
	BatteryPct    *int   `json:"battery_pct"`
}

// LifeTestMode is a test-mode transition.
type LifeTestMode struct {
	On  bool   `json:"on"`
	Why string `json:"why"`
}

// LifeRecovery is a recovery-walk state change.
type LifeRecovery struct {
	State   string `json:"state"`
	Outcome string `json:"outcome"`
}

// LifeBundleRefused names the path (never a value) a bundle was refused at.
type LifeBundleRefused struct {
	Path string `json:"path"`
}

// LifeOutboxDropped counts reports the outbox dropped.
type LifeOutboxDropped struct {
	Reports int    `json:"reports"`
	Why     string `json:"why"`
}

// lifeBody returns the kind's field struct (nil for kinds without
// fields) and whether exactly the right pointer is set.
func (l Life) lifeBody() (any, bool) {
	set := map[string]any{}
	if l.ProcessStart != nil {
		set[LifeKindProcessStart] = l.ProcessStart
	}
	if l.VPN != nil {
		set[LifeKindVPN] = l.VPN
	}
	if l.Watchdog != nil {
		set[LifeKindWatchdog] = l.Watchdog
	}
	if l.Power != nil {
		set[LifeKindPower] = l.Power
	}
	if l.TestMode != nil {
		set[LifeKindTestMode] = l.TestMode
	}
	if l.Recovery != nil {
		set[LifeKindRecovery] = l.Recovery
	}
	if l.BundleRefused != nil {
		set[LifeKindBundleRefused] = l.BundleRefused
	}
	if l.OutboxDropped != nil {
		set[LifeKindOutboxDropped] = l.OutboxDropped
	}
	switch l.Kind {
	case LifeKindEngineInit, LifeKindEngineShutdown:
		return nil, len(set) == 0
	}
	body, ok := set[l.Kind]
	return body, ok && len(set) == 1
}

// MarshalJSON writes at, kind, then the kind's fields.
func (l Life) MarshalJSON() ([]byte, error) {
	body, ok := l.lifeBody()
	if !ok {
		return nil, fmt.Errorf("%w: life entry fields do not match its kind", ErrInvalid)
	}
	head, err := json.Marshal(struct {
		At   string `json:"at"`
		Kind string `json:"kind"`
	}{l.At, l.Kind})
	if err != nil {
		return nil, err
	}
	if body == nil {
		return head, nil
	}
	rest, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if len(rest) <= 2 { // "{}"
		return head, nil
	}
	out := append(head[:len(head)-1:len(head)-1], ',')
	return append(out, rest[1:]...), nil
}

// UnmarshalJSON reads a life entry strictly: exactly at, kind and the
// kind's fields.
func (l *Life) UnmarshalJSON(raw []byte) error {
	bad := fmt.Errorf("%w: life entry", ErrInvalid)
	top, err := strictObject(raw)
	if err != nil {
		return bad
	}
	var out Life
	if jsonString(top["at"], &out.At) != nil || jsonString(top["kind"], &out.Kind) != nil {
		return bad
	}
	delete(top, "at")
	delete(top, "kind")
	var dst any
	switch out.Kind {
	case LifeKindEngineInit, LifeKindEngineShutdown:
		if len(top) != 0 {
			return bad
		}
		*l = out
		return nil
	case LifeKindProcessStart:
		out.ProcessStart = &LifeProcessStart{}
		dst = out.ProcessStart
	case LifeKindVPN:
		out.VPN = &LifeVPN{}
		dst = out.VPN
	case LifeKindWatchdog:
		out.Watchdog = &LifeWatchdog{}
		dst = out.Watchdog
	case LifeKindPower:
		out.Power = &LifePower{}
		dst = out.Power
	case LifeKindTestMode:
		out.TestMode = &LifeTestMode{}
		dst = out.TestMode
	case LifeKindRecovery:
		out.Recovery = &LifeRecovery{}
		dst = out.Recovery
	case LifeKindBundleRefused:
		out.BundleRefused = &LifeBundleRefused{}
		dst = out.BundleRefused
	case LifeKindOutboxDropped:
		out.OutboxDropped = &LifeOutboxDropped{}
		dst = out.OutboxDropped
	default:
		return bad
	}
	if !sameKeys(top, jsonFieldNames(dst), optionalFieldNames(dst)) {
		return bad
	}
	rest, err := json.Marshal(top)
	if err != nil {
		return bad
	}
	dec := json.NewDecoder(bytes.NewReader(rest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return bad
	}
	*l = out
	return nil
}

// jsonFieldNames lists the members a kind must have (every field
// without omitempty).
func jsonFieldNames(v any) []string { return fieldNames(v, false) }

// optionalFieldNames lists the members a kind may have (omitempty).
func optionalFieldNames(v any) []string { return fieldNames(v, true) }

func fieldNames(v any, optional bool) []string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []string
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		if strings.Contains(","+opts+",", ",omitempty,") == optional {
			out = append(out, name)
		}
	}
	return out
}

// sameKeys: m has every one of names, and nothing beyond names and optional.
func sameKeys(m map[string]json.RawMessage, names, optional []string) bool {
	for _, n := range names {
		if _, ok := m[n]; !ok {
			return false
		}
	}
	extra := 0
	for _, n := range optional {
		if _, ok := m[n]; ok {
			extra++
		}
	}
	return len(m) == len(names)+extra
}

// jsonString decodes a JSON string member (never null or another type).
func jsonString(raw json.RawMessage, dst *string) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		return errors.New("not a string")
	}
	return json.Unmarshal(t, dst)
}
