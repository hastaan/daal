//go:build !nofieldtest

package fieldtest

// events.go — host events (§11.3): one flat JSON object {"kind", …},
// at most 4 KiB, every field a closed word, a bounded number or a
// bounded label. Anything else is refused (engine_fieldtest_event -1).

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"time"

	ftr "daal/bundle-go/fieldtestreport"
)

// MaxEventBytes caps one host event.
const MaxEventBytes = 4 << 10

// ErrEvent is every refusal of a host event. It never quotes a value.
var ErrEvent = errors.New("fieldtest: malformed host event")

// Event is one parsed host event.
type Event struct {
	Kind string
	// Life is set for process_start, vpn, watchdog and power.
	Life *ftr.Life
	// Device is set for process_start (and is all a resent one carries).
	Device *ftr.Device
	// Net is set for net (At, Src, NetRef, PublicIP, Colo, Loc are the
	// recorder's).
	Net *ftr.Net
	// Restart: a process_start that the `restart` trigger fires on.
	Restart bool
}

var (
	reEvWord     = regexp.MustCompile(`^[a-z0-9_]{0,32}$`)
	reEvRelease  = regexp.MustCompile(`^[0-9.]{0,8}$`)
	reEvMCCMNC   = regexp.MustCompile(`^([0-9]{5,6})?$`)
	reEvHostname = regexp.MustCompile(`^([A-Za-z0-9-]{1,63}\.)+([A-Za-z]{2,24}|[Xx][Nn]--[A-Za-z0-9-]{1,59})$`)
)

// evObj is a strict member reader.
type evObj struct {
	m    map[string]json.RawMessage
	seen map[string]bool
	err  bool
}

func (o *evObj) raw(k string, optional bool) (json.RawMessage, bool) {
	v, ok := o.m[k]
	if !ok {
		if !optional {
			o.err = true
		}
		return nil, false
	}
	o.seen[k] = true
	return v, true
}

func (o *evObj) str(k string, optional bool) string {
	v, ok := o.raw(k, optional)
	if !ok {
		return ""
	}
	var s string
	if t := bytes.TrimSpace(v); len(t) == 0 || t[0] != '"' || json.Unmarshal(t, &s) != nil {
		o.err = true
	}
	return s
}

func (o *evObj) word(k string, set map[string]bool, optional bool) string {
	s := o.str(k, optional)
	if o.err {
		return ""
	}
	if _, present := o.m[k]; !present {
		return ""
	}
	if set != nil && !set[s] || set == nil && !reEvWord.MatchString(s) {
		o.err = true
	}
	return s
}

func (o *evObj) boolean(k string) bool {
	v, ok := o.raw(k, false)
	if !ok {
		return false
	}
	var b bool
	if json.Unmarshal(v, &b) != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		o.err = true
	}
	return b
}

// optBool reads a bool? member (null or absent = nil).
func (o *evObj) optBool(k string, required bool) *bool {
	v, ok := o.raw(k, !required)
	if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		return nil
	}
	var b bool
	if json.Unmarshal(v, &b) != nil {
		o.err = true
		return nil
	}
	return &b
}

// presentBool reads an optional member that is never null: nil when
// absent, an error when null or not a bool.
func (o *evObj) presentBool(k string) *bool {
	if _, has := o.m[k]; !has {
		return nil
	}
	b := o.boolean(k)
	if o.err {
		return nil
	}
	return &b
}

func (o *evObj) num(k string, lo, hi int, optional bool) (int, bool) {
	v, ok := o.raw(k, optional)
	if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		if ok && !optional {
			o.err = true
		}
		return 0, false
	}
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	if dec.Decode(&n) != nil {
		o.err = true
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i < int64(lo) || i > int64(hi) {
		o.err = true
		return 0, false
	}
	return int(i), true
}

func (o *evObj) label(k string, max int) string {
	s := o.str(k, false)
	if o.err {
		return ""
	}
	// Normalised, never refused (§3.5: every character outside
	// [A-Za-z0-9 _+-] becomes a space), so one odd operator name does not
	// cost the event.
	if len(s) > 8*max {
		s = s[:8*max]
	}
	return ftr.NormLabel(s, max)
}

func (o *evObj) done() bool {
	if o.err {
		return false
	}
	for k := range o.m {
		if !o.seen[k] {
			return false
		}
	}
	return true
}

func object(raw []byte) (*evObj, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	var m map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(t))
	if dec.Decode(&m) != nil || dec.More() || m == nil {
		return nil, false
	}
	return &evObj{m: m, seen: map[string]bool{}}, true
}

// eventTime reads a time the host sent: RFC 3339 (any precision) or
// "" (none). ok false when it is neither.
func eventTime(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z0700", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return ftr.Time(t), true
		}
	}
	return "", false
}

var (
	evNetTypes   = map[string]bool{"wifi": true, "cellular": true, "ethernet": true, "vpn": true, "none": true}
	evPrivateDNS = map[string]bool{"off": true, "opportunistic": true, "strict": true}
	// restartQuiet: exit reasons the `restart` trigger does not fire on.
	restartQuiet = map[string]bool{"user_requested": true, "user_stopped": true, "package_updated": true}
)

// ParseEvent reads one host event (§11.3). now stamps the record.
func ParseEvent(raw []byte, now time.Time) (Event, error) {
	if len(raw) == 0 || len(raw) > MaxEventBytes {
		return Event{}, ErrEvent
	}
	o, ok := object(raw)
	if !ok {
		return Event{}, ErrEvent
	}
	at := ftr.Time(now)
	ev := Event{Kind: o.str("kind", false)}
	if o.err {
		return Event{}, ErrEvent
	}
	switch ev.Kind {
	case ftr.LifeKindProcessStart:
		exitRaw, _ := o.raw("exit", false)
		eo, ok := object(exitRaw)
		if !ok {
			return Event{}, ErrEvent
		}
		var ex ftr.Exit
		ex.Reason = eo.word("reason", ftr.ExitReasons, false)
		if n, ok := eo.num("status", -1<<31, 1<<31-1, true); ok {
			ex.Status = n
		}
		if s := eo.str("at", true); !eo.err {
			t, ok := eventTime(s)
			if !ok {
				return Event{}, ErrEvent
			}
			ex.At = t
		}
		if !eo.done() {
			return Event{}, ErrEvent
		}
		ps := &ftr.LifeProcessStart{Exit: ex}
		ps.VPNWanted = o.boolean("vpn_wanted")
		ps.VPNRunning = o.boolean("vpn_running")
		ps.SDK, _ = o.num("sdk", 0, 1000, false)
		ps.Release = o.str("release", false)
		if !reEvRelease.MatchString(ps.Release) {
			return Event{}, ErrEvent
		}
		ps.Maker = o.label("maker", 24)
		ps.Model = o.label("model", 40)
		ps.LowRAM = o.optBool("low_ram", false)
		// `resent`: optional, never null. The same process's event sent
		// again because test mode came on after it started (field finding
		// 2026-12-15: an empty device block): its device facts only.
		resent := false
		if _, has := o.m["resent"]; has {
			if b := o.optBool("resent", true); b != nil {
				resent = *b
			} else {
				o.err = true
			}
		}
		if !o.done() {
			return Event{}, ErrEvent
		}
		ev.Device = &ftr.Device{Platform: "android", SDK: ps.SDK, Release: ps.Release, Maker: ps.Maker, Model: ps.Model, LowRAM: ps.LowRAM}
		if resent {
			// The process did not start now: no Life entry, no restart.
			return ev, nil
		}
		ev.Life = &ftr.Life{At: at, Kind: ev.Kind, ProcessStart: ps}
		ev.Restart = !restartQuiet[ex.Reason] || (ps.VPNWanted && !ps.VPNRunning)
	case ftr.LifeKindVPN:
		v := &ftr.LifeVPN{}
		v.What = o.word("what", ftr.VPNWhats, false)
		v.Gen, _ = o.num("gen", 0, 1<<31-1, false)
		v.Origin = o.word("origin", ftr.VPNOrigins, false)
		v.Why = o.word("why", nil, false)
		v.Retry, _ = o.num("retry", 0, 1<<31-1, false)
		// The plugin's VPN permission step only; absent elsewhere.
		// Optional, never null (§11.3, as the desktop checker reads it).
		if _, has := o.m["elapsed_ms"]; has {
			if n, ok := o.num("elapsed_ms", 0, 1<<31-1, false); ok {
				v.ElapsedMS = &n
			}
		}
		v.OtherVPN = o.presentBool("other_vpn")
		if !o.done() {
			return Event{}, ErrEvent
		}
		ev.Life = &ftr.Life{At: at, Kind: ev.Kind, VPN: v}
	case ftr.LifeKindWatchdog:
		w := &ftr.LifeWatchdog{}
		w.Decision = o.word("decision", ftr.WatchDecisions, false)
		w.Why = o.word("why", nil, false)
		if !o.done() {
			return Event{}, ErrEvent
		}
		ev.Life = &ftr.Life{At: at, Kind: ev.Kind, Watchdog: w}
	case ftr.LifeKindPower:
		p := &ftr.LifePower{}
		p.PowerSave = o.boolean("power_save")
		p.Idle = o.boolean("idle")
		p.BatteryExempt = o.boolean("battery_exempt")
		p.DataSaver = o.word("data_saver", ftr.DataSavers, false)
		p.AlwaysOn = o.optBool("always_on", true)
		p.Lockdown = o.optBool("lockdown", true)
		p.Charging = o.optBool("charging", true)
		if n, ok := o.num("battery_pct", 0, 100, true); ok {
			p.BatteryPct = &n
		}
		if !o.done() {
			return Event{}, ErrEvent
		}
		ev.Life = &ftr.Life{At: at, Kind: ev.Kind, Power: p}
	case "net":
		n := &ftr.Net{At: at, Src: "host", DNSServers: []string{}, PrivateDNS: "unknown"}
		n.Kind = o.word("type", evNetTypes, false)
		n.Validated = o.optBool("validated", false)
		n.Metered = o.optBool("metered", false)
		n.Roaming = o.optBool("roaming", false)
		n.Captive = o.optBool("captive", false)
		n.IPv6 = o.optBool("ipv6", false)
		n.OtherVPN = o.presentBool("other_vpn")
		n.SimMCCMNC = o.str("sim_mccmnc", false)
		if !reEvMCCMNC.MatchString(n.SimMCCMNC) {
			return Event{}, ErrEvent
		}
		n.SimOperator = o.label("sim_operator", 32)
		n.NetOperator = o.label("net_operator", 32)
		if dnsRaw, ok := o.raw("dns", false); ok {
			var dns []string
			if json.Unmarshal(dnsRaw, &dns) != nil || len(dns) > 4 {
				return Event{}, ErrEvent
			}
			for _, d := range dns {
				a, err := netip.ParseAddr(d)
				if err != nil || a.Zone() != "" {
					return Event{}, ErrEvent
				}
				n.DNSServers = append(n.DNSServers, a.String())
			}
		}
		if _, ok := o.m["private_dns"]; ok {
			n.PrivateDNS = o.word("private_dns", evPrivateDNS, false)
		}
		if _, ok := o.m["private_dns_name"]; ok {
			name := o.str("private_dns_name", false)
			if name != "" && (len(name) > 64 || !reEvHostname.MatchString(name)) {
				return Event{}, ErrEvent
			}
			n.PrivateDNSName = strings.ToLower(name)
		}
		if !o.done() {
			return Event{}, ErrEvent
		}
		ev.Net = n
	default:
		return Event{}, ErrEvent
	}
	return ev, nil
}
