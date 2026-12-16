package fieldtestreport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ValidateError names WHERE a bundle failed and which rule of §3.5, never
// the value or the deny entry (the deny set holds the slot, the token and
// the drop URL). Rule 1: schema; 2: secret shape; 3: an address outside
// the named fields; 4: a deny-set hit.
type ValidateError struct {
	Path string
	Rule int
}

func (e *ValidateError) Error() string {
	return fmt.Sprintf("%s: %s (rule %d)", ErrInvalid.Error(), e.Path, e.Rule)
}

// Unwrap lets errors.Is(err, ErrInvalid) hold.
func (e *ValidateError) Unwrap() error { return ErrInvalid }

func schemaErr(path string) error { return &ValidateError{Path: path, Rule: 1} }

// ---- closed vocabularies ------------------------------------------------

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

var (
	Triggers       = set("pass_failed", "reconnected", "restart", "network_test", "daily", "person")
	Platforms      = set("android", "linux", "windows", "macos", "ios")
	NetSrcs        = set("host", "trace")
	NetKinds       = set("wifi", "cellular", "ethernet", "vpn", "none", "unknown")
	PrivateDNSs    = set("off", "opportunistic", "strict", "unknown")
	PassOrigins    = set("auto", "fall", "recheck", "person", "scope", "standby", "route")
	TryPhases      = set("reach", "handshake", "carry", "")
	TryStops       = set("timeout", "reset", "refused", "closed", "")
	WalkTriggers   = set("scheduled", "failure", "person", "recovery", "standby")
	WalkClasses    = set("github", "google", "goproxy", "jsdelivr", "dns", "r2", "https", "cdn", "other")
	UploadPaths    = set("tunnel", "direct", "recovery", "skipped")
	LegDials       = set("ok", "timeout", "refused", "reset", "dns", "unreachable", "local_blocked", "other", "")
	LegTLSs        = set("ok", "alert", "eof", "reset", "timeout", "cert", "alpn", "")
	LegRedirects   = set("ok", "refused", "none")
	ExitReasons    = set("unknown", "exit_self", "signaled", "low_memory", "crash", "crash_native", "anr", "init_failure", "permission_change", "excessive_resource", "user_requested", "user_stopped", "dependency_died", "other", "freezer", "package_state_change", "package_updated")
	VPNWhats       = set("start", "established", "stop", "revoke", "establish_failed", "consent_asked", "consent_blocked", "consent_denied", "start_failed")
	VPNOrigins     = set("user", "stay_on", "boot", "always_on", "watchdog", "reconnect", "other")
	WatchDecisions = set("restart", "skip", "ok")
	DataSavers     = set("enabled", "whitelisted", "disabled")
	diagTriggers   = set("pass_failed", "person", "daily")
	probeTriggers  = set("network_test", "person", "daily")
)

var (
	reWord       = regexp.MustCompile(`^[a-z0-9_:#.-]{0,32}$`)
	reVariant    = regexp.MustCompile(`^[a-z0-9:#-]{0,32}$`)
	reRef8       = regexp.MustCompile(`^[0-9a-f]{8}$`)
	reReportID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	reTime       = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z$`)
	reAppVersion = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,24}$`)
	reCommit     = regexp.MustCompile(`^[0-9a-f]+(-dirty)?(-test)?(-ft)?$`)
	reRelease    = regexp.MustCompile(`^[0-9.]{0,8}$`)
	reLabel      = regexp.MustCompile(`^[A-Za-z0-9 _+-]*$`)
	reMCCMNC     = regexp.MustCompile(`^([0-9]{5,6})?$`)
	reColo       = regexp.MustCompile(`^([A-Z]{3,4})?$`)
	reLoc        = regexp.MustCompile(`^([A-Z]{2})?$`)
	reRefusePath = regexp.MustCompile(`^[a-z0-9_.\[\]]{1,64}$`)
	reHostname   = regexp.MustCompile(`^([A-Za-z0-9-]{1,63}\.)+([A-Za-z]{2,24}|[Xx][Nn]--[A-Za-z0-9-]{1,59})$`)
)

func isMarker(s string) bool { return s == MarkerHeld || s == MarkerWithheld }

func timeOK(s string) bool {
	if !reTime.MatchString(s) {
		return false
	}
	_, err := time.Parse(TimeFormat, s)
	return err == nil
}

func dateOK(s string) bool {
	t, err := time.Parse("2006-01-02", s)
	return err == nil && t.Format("2006-01-02") == s
}

// routeRefOK: §3.4 shape, or a marker.
func routeRefOK(s string) bool {
	return isMarker(s) || (reRouteRefRaw.MatchString(s) && !reHex12.MatchString(s))
}

func capOK(s string, max int) bool { return utf8.RuneCountInString(s) <= max }

// freeOK: a marker, or any text within the cap.
func freeOK(s string, max int) bool { return isMarker(s) || capOK(s, max) }

func labelOK(s string, max int) bool { return isMarker(s) || (capOK(s, max) && reLabel.MatchString(s)) }

// ipOK: an IPv4 or IPv6 literal (a named address field).
func ipOK(s string) bool {
	if s == "" || len(s) > 45 {
		return false
	}
	if strings.Contains(s, ":") {
		return ipv6Literal(s)
	}
	return ipv4Literal(s)
}

func ipv4Literal(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 || strconv.Itoa(n) != p {
			return false
		}
	}
	return true
}

func ipv6Literal(s string) bool {
	// Hex groups, one "::" at most, an optional dotted IPv4 tail.
	if strings.Count(s, "::") > 1 {
		return false
	}
	groups := strings.Split(s, ":")
	if len(groups) < 3 || len(groups) > 9 {
		return false
	}
	for i, g := range groups {
		if g == "" {
			continue
		}
		if i == len(groups)-1 && strings.Contains(g, ".") {
			if !ipv4Literal(g) {
				return false
			}
			continue
		}
		if len(g) > 4 {
			return false
		}
		for _, c := range g {
			if !isHex(c) {
				return false
			}
		}
	}
	return true
}

func isHex(c rune) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func ipOrEmpty(s string) bool { return s == "" || isMarker(s) || ipOK(s) }

func hostnameOK(s string) bool { return len(s) <= 64 && reHostname.MatchString(s) }

// ---- rule 1: schema -----------------------------------------------------

// schema checks §3.2–§3.4 (rule 1).
func (b *Bundle) schema() error {
	short := b.Short
	switch {
	case b.Kind != Kind:
		return schemaErr("kind")
	case b.V != Version:
		return schemaErr("v")
	case !reReportID.MatchString(b.ReportID):
		return schemaErr("report_id")
	case b.Seq < 1:
		return schemaErr("seq")
	case !Triggers[b.Trigger]:
		return schemaErr("trigger")
	case !timeOK(b.MadeAt):
		return schemaErr("made_at")
	case !dateOK(b.Until):
		return schemaErr("until")
	case !reRef8.MatchString(b.Tester.SlotRef):
		return schemaErr("tester.slot_ref")
	}
	a := b.App
	switch {
	case !(isMarker(a.Version) || reAppVersion.MatchString(a.Version)):
		return schemaErr("app.version")
	case !(isMarker(a.Commit) || (len(a.Commit) <= 24 && reCommit.MatchString(a.Commit))):
		return schemaErr("app.commit")
	case !(isMarker(a.Engine) || (a.Engine != "" && capOK(a.Engine, 64) && printable(a.Engine))):
		return schemaErr("app.engine")
	case a.Build != "fieldtest":
		return schemaErr("app.build")
	}
	d := b.Device
	switch {
	case !Platforms[d.Platform]:
		return schemaErr("device.platform")
	case d.SDK < 0 || d.SDK > 1000:
		return schemaErr("device.sdk")
	case !(isMarker(d.Release) || reRelease.MatchString(d.Release)):
		return schemaErr("device.release")
	case !labelOK(d.Maker, 24):
		return schemaErr("device.maker")
	case !labelOK(d.Model, 40):
		return schemaErr("device.model")
	}
	if b.Dropped.Reports < 0 || b.Dropped.Parts < 0 {
		return schemaErr("dropped")
	}
	c := b.Cut
	if c.Log < 0 || c.Passes < 0 || c.Networks < 0 || c.Life < 0 {
		return schemaErr("cut")
	}
	lim := func(full, shrt int) int {
		if short {
			return shrt
		}
		return full
	}
	switch {
	case len(b.Networks) > lim(MaxNetworks, MaxShortNetworks):
		return schemaErr("networks")
	case len(b.Passes) > lim(MaxPasses, MaxShortPasses):
		return schemaErr("passes")
	case len(b.Ladder) > lim(MaxLadder, 0):
		return schemaErr("ladder")
	case len(b.Life) > lim(MaxLife, MaxShortLife):
		return schemaErr("life")
	case len(b.Uploads) > lim(MaxUploads, MaxShortUploads):
		return schemaErr("uploads")
	case len(b.NetMem) > lim(MaxNetMem, 0):
		return schemaErr("netmem")
	case len(b.Log) > lim(MaxLog, 0):
		return schemaErr("log")
	}
	for i := range b.Networks {
		if err := b.Networks[i].schema(fmt.Sprintf("networks[%d]", i)); err != nil {
			return err
		}
	}
	for i := range b.Passes {
		if err := b.Passes[i].schema(fmt.Sprintf("passes[%d]", i)); err != nil {
			return err
		}
	}
	for i := range b.Ladder {
		if err := b.Ladder[i].schema(fmt.Sprintf("ladder[%d]", i)); err != nil {
			return err
		}
	}
	for i := range b.Life {
		if err := b.Life[i].schema(fmt.Sprintf("life[%d]", i)); err != nil {
			return err
		}
	}
	for i := range b.Uploads {
		if err := b.Uploads[i].schema(fmt.Sprintf("uploads[%d]", i)); err != nil {
			return err
		}
	}
	for i, m := range b.NetMem {
		p := fmt.Sprintf("netmem[%d]", i)
		switch {
		case !reRef8.MatchString(m.NetRef):
			return schemaErr(p + ".net_ref")
		case !routeRefOK(m.Route):
			return schemaErr(p + ".route")
		case m.OK < 0 || m.Fails < 0:
			return schemaErr(p)
		case !reWord.MatchString(m.LastCat):
			return schemaErr(p + ".last_cat")
		}
	}
	for i, l := range b.Log {
		p := fmt.Sprintf("log[%d]", i)
		if !timeOK(l.T) {
			return schemaErr(p + ".t")
		}
		if !freeOK(l.M, MaxLogLine) {
			return schemaErr(p + ".m")
		}
	}
	// diagnostics: an object or null, ≤ 64 KiB; only in full bundles of
	// the triggers that carry it.
	diag := bytes.TrimSpace(b.Diagnostics)
	if len(diag) != 0 && !bytes.Equal(diag, []byte("null")) {
		if short || !diagTriggers[b.Trigger] || len(diag) > MaxDiagnostics || diag[0] != '{' {
			return schemaErr("diagnostics")
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(diag, &m) != nil || m == nil {
			return schemaErr("diagnostics")
		}
	}
	if b.Probe != nil {
		if !probeTriggers[b.Trigger] && !short {
			return schemaErr("probe")
		}
		if err := b.Probe.Validate(); err != nil {
			return schemaErr("probe")
		}
		if short {
			// The short form carries summary, findings and failures only.
			if len(b.Probe.Probes) != 0 {
				return schemaErr("probe.probes")
			}
			raw, err := json.Marshal(b.Probe)
			if err != nil {
				return schemaErr("probe")
			}
			var top map[string]json.RawMessage
			if json.Unmarshal(raw, &top) != nil {
				return schemaErr("probe")
			}
			if t, ok := top["test"]; ok && !bytes.Equal(bytes.TrimSpace(t), []byte("null")) {
				return schemaErr("probe.test")
			}
		}
	}
	return nil
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (n *Net) schema(p string) error {
	switch {
	case !timeOK(n.At):
		return schemaErr(p + ".at")
	case !NetSrcs[n.Src]:
		return schemaErr(p + ".src")
	case !NetKinds[n.Kind]:
		return schemaErr(p + ".kind")
	case !reRef8.MatchString(n.NetRef):
		return schemaErr(p + ".net_ref")
	case !(isMarker(n.SimMCCMNC) || reMCCMNC.MatchString(n.SimMCCMNC)):
		return schemaErr(p + ".sim_mccmnc")
	case !labelOK(n.SimOperator, 32):
		return schemaErr(p + ".sim_operator")
	case !labelOK(n.NetOperator, 32):
		return schemaErr(p + ".net_operator")
	case len(n.DNSServers) > 4:
		return schemaErr(p + ".dns_servers")
	case !PrivateDNSs[n.PrivateDNS]:
		return schemaErr(p + ".private_dns")
	case !(n.PrivateDNSName == "" || isMarker(n.PrivateDNSName) || hostnameOK(n.PrivateDNSName)):
		return schemaErr(p + ".private_dns_name")
	case !ipOrEmpty(n.PublicIP):
		return schemaErr(p + ".public_ip")
	case !(isMarker(n.Colo) || reColo.MatchString(n.Colo)):
		return schemaErr(p + ".colo")
	case !(isMarker(n.Loc) || reLoc.MatchString(n.Loc)):
		return schemaErr(p + ".loc")
	}
	for i, s := range n.DNSServers {
		if !(isMarker(s) || ipOK(s)) {
			return schemaErr(fmt.Sprintf("%s.dns_servers[%d]", p, i))
		}
	}
	// public_ip, colo and loc come only from a trace.
	if n.Src != "trace" && (n.PublicIP != "" || n.Colo != "" || n.Loc != "") {
		return schemaErr(p + ".public_ip")
	}
	return nil
}

func (ps *Pass) schema(p string) error {
	switch {
	case ps.N < 0:
		return schemaErr(p + ".n")
	case !timeOK(ps.Start):
		return schemaErr(p + ".start")
	case ps.DurMs < 0:
		return schemaErr(p + ".dur_ms")
	case !PassOrigins[ps.Origin]:
		return schemaErr(p + ".origin")
	case !reWord.MatchString(ps.Verdict):
		return schemaErr(p + ".verdict")
	case ps.Derived != "" && (!reWord.MatchString(ps.Derived) || ps.Verdict != "looking_for_address"):
		return schemaErr(p + ".derived")
	case ps.Candidates < 0:
		return schemaErr(p + ".candidates")
	case !reRef8.MatchString(ps.NetRef):
		return schemaErr(p + ".net_ref")
	case len(ps.Tries) > MaxTries:
		return schemaErr(p + ".tries")
	}
	for i := range ps.Tries {
		t := &ps.Tries[i]
		q := fmt.Sprintf("%s.tries[%d]", p, i)
		switch {
		case !routeRefOK(t.Route):
			return schemaErr(q + ".route")
		case !reRef8.MatchString(t.PackRef):
			return schemaErr(q + ".pack_ref")
		case !reWord.MatchString(t.Family):
			return schemaErr(q + ".family")
		case t.Relay < 0:
			return schemaErr(q + ".relay")
		case !reVariant.MatchString(t.Variant):
			return schemaErr(q + ".variant")
		case !reWord.MatchString(t.Why), !reWord.MatchString(t.Result), !reWord.MatchString(t.Category),
			!reWord.MatchString(t.Refined), !reWord.MatchString(t.Refused):
			return schemaErr(q)
		case !(t.RacedWith == "" || routeRefOK(t.RacedWith)):
			return schemaErr(q + ".raced_with")
		case t.OffMs < 0 || t.TookMs < 0 || t.SetupMs < 0 || t.DialMs < 0 || t.ConnectMs < 0:
			return schemaErr(q)
		case !TryPhases[t.Phase]:
			return schemaErr(q + ".phase")
		case !TryStops[t.Stop]:
			return schemaErr(q + ".stop")
		case !freeOK(t.Msg, MaxMsg):
			return schemaErr(q + ".msg")
		}
	}
	return nil
}

func (w *Walk) schema(p string) error {
	switch {
	case !timeOK(w.At):
		return schemaErr(p + ".at")
	case !WalkTriggers[w.Trigger]:
		return schemaErr(p + ".trigger")
	case !reRef8.MatchString(w.PackRef):
		return schemaErr(p + ".pack_ref")
	case w.ElapsedMs < 0 || w.GoogleConns < 0 || w.StandbyAccepted < 0:
		return schemaErr(p)
	case len(w.Classes) > 12:
		return schemaErr(p + ".classes")
	}
	for k, v := range w.Classes {
		if !WalkClasses[k] || !reWord.MatchString(v) {
			return schemaErr(p + ".classes")
		}
	}
	return nil
}

func (u *Upload) schema(p string) error {
	switch {
	case !timeOK(u.At):
		return schemaErr(p + ".at")
	case !UploadPaths[u.Path]:
		return schemaErr(p + ".path")
	case !reWord.MatchString(u.Why):
		return schemaErr(p + ".why")
	case !reWord.MatchString(u.NetKind):
		return schemaErr(p + ".net_kind")
	case u.Conns < 0 || u.Conns > 2 || u.PartsSent < 0 || u.PartsOK < 0 || u.Bytes < 0 || u.TotalMs < 0:
		return schemaErr(p)
	case !reWord.MatchString(u.Answer):
		return schemaErr(p + ".answer")
	}
	if err := u.Front.schema(p + ".front"); err != nil {
		return err
	}
	if u.Plain != nil {
		return u.Plain.schema(p + ".plain")
	}
	return nil
}

func (l *Leg) schema(p string) error {
	switch {
	case !LegDials[l.Dial]:
		return schemaErr(p + ".dial")
	case !LegTLSs[l.TLS]:
		return schemaErr(p + ".tls")
	case !LegRedirects[l.Redirect]:
		return schemaErr(p + ".redirect")
	case l.DialMs < 0 || l.TLSMs < 0 || l.Ms < 0 || l.HTTP < 0 || l.HTTP > 999:
		return schemaErr(p)
	}
	return nil
}

func (l *Life) schema(p string) error {
	if !timeOK(l.At) {
		return schemaErr(p + ".at")
	}
	if _, ok := l.lifeBody(); !ok {
		return schemaErr(p + ".kind")
	}
	switch l.Kind {
	case LifeKindProcessStart:
		s := l.ProcessStart
		switch {
		case !ExitReasons[s.Exit.Reason]:
			return schemaErr(p + ".exit.reason")
		case !(s.Exit.At == "" || timeOK(s.Exit.At)):
			return schemaErr(p + ".exit.at")
		case s.SDK < 0 || s.SDK > 1000:
			return schemaErr(p + ".sdk")
		case !(isMarker(s.Release) || reRelease.MatchString(s.Release)):
			return schemaErr(p + ".release")
		case !labelOK(s.Maker, 24):
			return schemaErr(p + ".maker")
		case !labelOK(s.Model, 40):
			return schemaErr(p + ".model")
		}
	case LifeKindVPN:
		v := l.VPN
		switch {
		case !VPNWhats[v.What]:
			return schemaErr(p + ".what")
		case !VPNOrigins[v.Origin]:
			return schemaErr(p + ".origin")
		case !reWord.MatchString(v.Why):
			return schemaErr(p + ".why")
		case v.Gen < 0 || v.Retry < 0:
			return schemaErr(p)
		case v.ElapsedMS != nil && *v.ElapsedMS < 0:
			return schemaErr(p + ".elapsed_ms")
		}
	case LifeKindWatchdog:
		if !WatchDecisions[l.Watchdog.Decision] || !reWord.MatchString(l.Watchdog.Why) {
			return schemaErr(p)
		}
	case LifeKindPower:
		w := l.Power
		if !DataSavers[w.DataSaver] {
			return schemaErr(p + ".data_saver")
		}
		if w.BatteryPct != nil && (*w.BatteryPct < 0 || *w.BatteryPct > 100) {
			return schemaErr(p + ".battery_pct")
		}
	case LifeKindTestMode:
		if !reWord.MatchString(l.TestMode.Why) {
			return schemaErr(p + ".why")
		}
	case LifeKindRecovery:
		if !reWord.MatchString(l.Recovery.State) || !reWord.MatchString(l.Recovery.Outcome) {
			return schemaErr(p)
		}
	case LifeKindBundleRefused:
		// A marker too: a path such as probe.test.trace.ip has a
		// hostname's shape, and Sanitize must be able to withhold it.
		if !(isMarker(l.BundleRefused.Path) || reRefusePath.MatchString(l.BundleRefused.Path)) {
			return schemaErr(p + ".path")
		}
	case LifeKindOutboxDropped:
		if l.OutboxDropped.Reports < 0 || !reWord.MatchString(l.OutboxDropped.Why) {
			return schemaErr(p)
		}
	}
	return nil
}

// ---- rules 2–4: shapes, addresses, deny set -----------------------------

// Paths where an address is the value (rule 3 does not apply there).
var addressPaths = set(
	"networks[].dns_servers[]", "networks[].public_ip", "networks[].private_dns_name",
	"probe.test.resolvers[]", "probe.test.trace.ip", "probe.test.probes[].answers[]",
	"probe.test.probes[].resolver",
)

// Paths whose shapes the v2 schema fixes (rules 2 and 3 do not apply).
var shapeExempt = set("probe.app.targets_list_sha256", "probe.app.build",
	"probe.app.targets_list_version", "probe.report_id")

// Paths matched only against the IP part of rule 3.
var ipOnlyPaths = set("app.version", "app.engine")

// normDeny lowercases the deny entries of length ≥ 4.
func normDeny(deny []string) []string {
	var out []string
	for _, d := range deny {
		if utf8.RuneCountInString(d) >= 4 {
			out = append(out, strings.ToLower(d))
		}
	}
	return out
}

// checkString applies rules 2–4 to one string at its generic path (array
// indices as "[]"). 0 when it passes.
func checkString(s, gpath string, deny []string) int {
	if isMarker(s) {
		return 0
	}
	if len(deny) > 0 {
		low := strings.ToLower(s)
		for _, d := range deny {
			if strings.Contains(low, d) {
				return 4
			}
		}
	}
	if shapeExempt[gpath] {
		return 0
	}
	if ipOnlyPaths[gpath] {
		if addressShape(s, false) {
			return 3
		}
		return 0
	}
	if secretShape(s) != 0 {
		return 2
	}
	if !addressPaths[gpath] && addressShape(s, true) {
		return 3
	}
	return 0
}

// finding is one string that failed rules 2–4.
type finding struct {
	path  string // concrete path, e.g. log[12].m
	gpath string // generic path, e.g. log[].m
	rule  int
	key   bool // the failing string is an object key
}

// walk visits every string (and object key) of the tree.
func walk(v any, path, gpath string, visit func(s, path, gpath string, key bool)) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p, g := k, k
			if path != "" {
				p, g = path+"."+k, gpath+"."+k
			}
			visit(k, path, gpath, true)
			walk(t[k], p, g, visit)
		}
	case []any:
		for i, e := range t {
			walk(e, fmt.Sprintf("%s[%d]", path, i), gpath+"[]", visit)
		}
	case string:
		visit(t, path, gpath, false)
	}
}

// findings lists every string of the tree that fails rules 2–4.
func findings(tree any, deny []string) []finding {
	var out []finding
	walk(tree, "", "", func(s, path, gpath string, key bool) {
		if key {
			// A member name: only free objects (diagnostics) have names
			// the schema did not fix; check them like values.
			if r := checkString(s, gpath+".{key}", deny); r != 0 {
				out = append(out, finding{path: path, gpath: gpath, rule: r, key: true})
			}
			return
		}
		if r := checkString(s, gpath, deny); r != 0 {
			out = append(out, finding{path: path, gpath: gpath, rule: r})
		}
	})
	return out
}

// reportPath is what an error may say about a path: below diagnostics
// the member names are free text, so the path stops there.
func reportPath(f finding) string {
	if f.path == "diagnostics" || strings.HasPrefix(f.path, "diagnostics.") || strings.HasPrefix(f.path, "diagnostics[") {
		return "diagnostics"
	}
	if f.path == "" {
		return "(top)"
	}
	return f.path
}

// tree is b as a generic JSON tree.
func (b *Bundle) tree() (any, error) {
	b.normalize()
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, schemaErr("(marshal)")
	}
	var t any
	if err := decodeGeneric(raw, &t); err != nil {
		return nil, schemaErr("(marshal)")
	}
	return t, nil
}

// Validate refuses the bundle when any rule of §3.5 fails: 1 schema
// (member sets, types, enums, caps, counts), 2 a secret shape anywhere,
// 3 an address outside the named fields, 4 a deny entry (length ≥ 4,
// case-insensitive substring) in any string. The error is a
// *ValidateError naming the path and the rule only. The Publisher's
// opener passes an empty deny set.
func (b *Bundle) Validate(deny []string) error {
	if err := b.schema(); err != nil {
		return err
	}
	t, err := b.tree()
	if err != nil {
		return err
	}
	if fs := findings(t, normDeny(deny)); len(fs) > 0 {
		return &ValidateError{Path: reportPath(fs[0]), Rule: fs[0].rule}
	}
	return nil
}

// Sanitize is the builder's recovery (§3.5), so that one odd value can
// never stop every report: an exact (case-insensitive) deny match in a
// named address field becomes "=held"; then every string that fails
// rules 2–4 becomes "=withheld", except a log line (dropped, counted in
// cut.log) and anything inside diagnostics (diagnostics set to null,
// cut.diagnostics). Then Validate(deny) runs; only a schema failure
// (rule 1, including a closed word that had to be withheld) is returned,
// and the caller refuses the bundle. b is changed in place.
func (b *Bundle) Sanitize(deny []string) error {
	nd := normDeny(deny)
	t, err := b.tree()
	if err != nil {
		return err
	}
	exact := map[string]bool{}
	for _, d := range nd {
		exact[d] = true
	}
	root, ok := t.(map[string]any)
	if !ok {
		return schemaErr("(top)")
	}
	// "=held" in the named address fields.
	var hold func(v any, gpath string) any
	hold = func(v any, gpath string) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				g := k
				if gpath != "" {
					g = gpath + "." + k
				}
				x[k] = hold(e, g)
			}
		case []any:
			for i := range x {
				x[i] = hold(x[i], gpath+"[]")
			}
		case string:
			if addressPaths[gpath] && exact[strings.ToLower(x)] {
				return MarkerHeld
			}
		}
		return v
	}
	hold(root, "")
	dropLog := map[int]bool{}
	dropDiag := false
	for _, f := range findings(root, nd) {
		switch {
		case f.path == "diagnostics" || strings.HasPrefix(f.path, "diagnostics.") || strings.HasPrefix(f.path, "diagnostics["):
			dropDiag = true
		case strings.HasPrefix(f.path, "log["):
			i, err := strconv.Atoi(f.path[4:strings.IndexByte(f.path, ']')])
			if err == nil {
				dropLog[i] = true
			}
		case f.key:
			return &ValidateError{Path: reportPath(f), Rule: f.rule}
		default:
			setPath(root, f.path, MarkerWithheld)
		}
	}
	if dropDiag {
		root["diagnostics"] = nil
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return schemaErr("(marshal)")
	}
	var nb Bundle
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&nb); err != nil {
		return schemaErr("(sanitize)")
	}
	if len(dropLog) > 0 {
		kept := nb.Log[:0]
		for i, l := range nb.Log {
			if !dropLog[i] {
				kept = append(kept, l)
			}
		}
		nb.Log = kept
		nb.Cut.Log += len(dropLog)
	}
	if dropDiag {
		nb.Diagnostics = json.RawMessage("null")
		nb.Cut.Diagnostics = true
	}
	*b = nb
	return b.Validate(deny)
}

// setPath replaces the string at a concrete path (a.b[3].c) in the tree.
func setPath(root map[string]any, path string, val string) {
	var cur any = root
	toks := splitPath(path)
	for i, tok := range toks {
		last := i == len(toks)-1
		switch c := cur.(type) {
		case map[string]any:
			if last {
				c[tok] = val
				return
			}
			cur = c[tok]
		case []any:
			n, err := strconv.Atoi(tok)
			if err != nil || n < 0 || n >= len(c) {
				return
			}
			if last {
				c[n] = val
				return
			}
			cur = c[n]
		default:
			return
		}
	}
}

// splitPath turns a.b[3].c into ["a", "b", "3", "c"]. Member names in the
// paths setPath sees are the schema's own (diagnostics is handled whole).
func splitPath(path string) []string {
	var out []string
	for _, part := range strings.Split(path, ".") {
		for {
			i := strings.IndexByte(part, '[')
			if i < 0 {
				if part != "" {
					out = append(out, part)
				}
				break
			}
			if i > 0 {
				out = append(out, part[:i])
			}
			j := strings.IndexByte(part, ']')
			if j < i {
				break
			}
			out = append(out, part[i+1:j])
			part = part[j+1:]
		}
	}
	return out
}
