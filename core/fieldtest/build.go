//go:build !nofieldtest

package fieldtest

// build.go — the bundle builder (§3.1–§3.5, §4.1–§4.3) and the person's
// armored report (§8).

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	ftr "daal/bundle-go/fieldtestreport"
)

// Errors of the person's report (§11.1 refused words).
var (
	ErrOff      = errors.New("off")
	ErrBusy     = errors.New("busy")
	ErrTooLarge = errors.New("too_large")
	ErrInternal = errors.New("error")
)

// hostData is what one build reads from the engine (outside s.mu).
type hostData struct {
	diag    json.RawMessage
	deny    []string
	packOf  map[string]string
	netmem  []ftr.NetMem
	probe   *fieldreport.Report
	probeAt time.Time
	engine  string
}

func (s *Session) hostData(trigger string, short bool) (hd hostData, err error) {
	h := s.host
	if h == nil {
		return hd, nil
	}
	deny, err := h.Deny()
	if err != nil {
		// The deny set could not be read in full: nothing is built
		// (Repair 2, RS-1). Rule 4 never runs on part of it.
		return hostData{}, err
	}
	hd.deny = s.denySet(deny)
	hd.packOf = h.PackOf()
	hd.engine = h.Engine()
	if short {
		hd.probe, hd.probeAt = h.LastProbe()
		return hd, nil
	}
	switch trigger {
	case "pass_failed", "person", "daily":
		hd.diag = h.Diagnostics()
	}
	switch trigger {
	case "person", "daily":
		hd.probe, hd.probeAt = h.LastProbe()
	}
	hd.netmem = h.NetMem()
	return hd, nil
}

// denySet adds the member's own secrets and the inbox's names to the
// engine's deny set (§3.5 rule 4).
func (s *Session) denySet(engineDeny []string) []string {
	m := s.act.Member
	out := append([]string(nil), engineDeny...)
	out = append(out, m.Drop, m.Slot, m.Tok)
	if i := strings.Index(m.Drop, "/macros/s/"); i >= 0 {
		id := strings.TrimSuffix(m.Drop[i+len("/macros/s/"):], "/exec")
		out = append(out, id)
	}
	return out
}

// Stamped by the field-test engine build (-ldflags -X in
// tools/build-engine-android.sh): the repository VERSION and the Settings
// commit id (DAAL_BUILD_COMMIT, e.g. "06e0620-ft"). Empty in go test and
// hand builds, which keep the engine_version / vcs fallback.
var (
	buildAppVersion string
	buildAppCommit  string
)

// appSection is the bundle's app section.
func appSection(engineVersion string) ftr.App {
	return appSectionFrom(engineVersion, buildAppVersion, buildAppCommit)
}

// appSectionFrom builds the app section from the engine version and the
// build stamps. A stamp that does not pass its rule is ignored and the
// fallback (the number inside engine_version, the vcs revision) is used,
// so a bad stamp can never get a report refused at seal time.
func appSectionFrom(engineVersion, stampVersion, stampCommit string) ftr.App {
	a := ftr.App{Version: "0", Commit: "0", Engine: ftr.Cap(engineVersion, 64), Build: "fieldtest"}
	if v := strings.TrimSpace(stampVersion); reStampVersion.MatchString(v) {
		a.Version = v
	} else if v := versionOf(engineVersion); v != "" {
		a.Version = v
	}
	if a.Engine == "" {
		a.Engine = "unknown"
	}
	if c := strings.TrimSuffix(strings.TrimSpace(stampCommit), "-ft"); reStampCommit.MatchString(c) {
		a.Commit = c
	} else if bi, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", false
		for _, kv := range bi.Settings {
			switch kv.Key {
			case "vcs.revision":
				rev = kv.Value
			case "vcs.modified":
				dirty = kv.Value == "true"
			}
		}
		if reHexRev.MatchString(rev) {
			if len(rev) > 7 {
				rev = rev[:7]
			}
			a.Commit = rev
			if dirty {
				a.Commit += "-dirty"
			}
		}
	}
	a.Commit += "-ft"
	return a
}

var (
	reHexRev   = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	reVersionN = regexp.MustCompile(`[0-9]+(\.[0-9]+){1,3}`)
	// Same rule as ftr's app.version.
	reStampVersion = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,24}$`)
	// {7,10}: with -dirty-test and the -ft added in appSectionFrom the
	// longest is 24 characters, the validator's cap on app.commit.
	reStampCommit = regexp.MustCompile(`^[0-9a-f]{7,10}(-dirty)?(-test)?$`)
)

// versionOf is the numeric version inside engine_version ("daal-core
// 0.9.0+v3-share" → "0.9.0").
func versionOf(v string) string { return reVersionN.FindString(v) }

// sinceLocked is where a bundle's rings begin (§4.2): the made time of
// the newest delivered report less an hour; everything when nothing was
// delivered for 14 days.
func (s *Session) sinceLocked(now time.Time) string {
	d := parseT(s.s.LastDeliveredMade)
	if d.IsZero() || now.Sub(d) > ttlDays*24*time.Hour {
		return ""
	}
	return ftr.Time(d.Add(-overlap))
}

// bundleLocked builds a bundle from the rings (s.mu held; no Host call).
func (s *Session) bundleLocked(trigger string, short bool, hd hostData, now time.Time, onlyLastPass bool) (*ftr.Bundle, error) {
	rid, err := ftr.NewReportID()
	if err != nil {
		return nil, err
	}
	since := s.sinceLocked(now)
	for _, r := range []func(time.Time){s.rs.pass.trim, s.rs.net.trim, s.rs.life.trim, s.rs.ladder.trim, s.rs.upload.trim, s.rs.log.trim} {
		r(now)
	}
	slotRef := s.act.SlotRef
	if len(slotRef) < 8 {
		slotRef = bundle.FieldTestSlotRef(s.act.Member.Slot)
	}
	dev := ftr.Device{Platform: platformWord(), Release: ""}
	if s.s.Device != nil {
		dev = *s.s.Device
		dev.Platform = platformWord()
	}
	b := &ftr.Bundle{
		Kind: ftr.Kind, V: ftr.Version, ReportID: rid, Seq: s.s.Seq + 1, Trigger: trigger,
		MadeAt: ftr.Time(now), Short: short, Until: s.act.UntilDay(),
		Tester: ftr.Tester{SlotRef: slotRef[:8]}, App: appSection(hd.engine), Device: dev,
		Dropped:  s.s.Dropped,
		Networks: s.rs.net.since(since), Passes: s.rs.pass.since(since), Ladder: s.rs.ladder.since(since),
		Life: s.rs.life.since(since), Uploads: s.rs.upload.since(since), NetMem: hd.netmem,
		Log: s.rs.log.since(since), Diagnostics: json.RawMessage("null"),
	}
	// The pack refs, from the route ids the tries were recorded with
	// (kept only as refs: the ids are mapped back through the held
	// routes' refs).
	refPack := map[string]string{}
	for id, pack := range hd.packOf {
		if pack != "" {
			refPack[ftr.RouteRef(id)] = ftr.PackRef(pack)
		}
	}
	for i := range b.Passes {
		tries := append([]ftr.Try(nil), b.Passes[i].Tries...)
		for j := range tries {
			if pr, ok := refPack[tries[j].Route]; ok {
				tries[j].PackRef = pr
			}
		}
		b.Passes[i].Tries = tries
	}
	if len(b.NetMem) > ftr.MaxNetMem {
		b.NetMem = b.NetMem[:ftr.MaxNetMem]
	}
	if short {
		b.Networks = tail(b.Networks, ftr.MaxShortNetworks)
		keep := ftr.MaxShortPasses
		if onlyLastPass {
			keep = 1
		}
		b.Passes = tail(b.Passes, keep)
		b.Life = tail(b.Life, ftr.MaxShortLife)
		b.Uploads = tail(b.Uploads, ftr.MaxShortUploads)
		b.Ladder, b.NetMem, b.Log = nil, nil, nil
		if hd.probe != nil && now.Sub(hd.probeAt) < probeMaxAge {
			b.Probe = shortProbe(hd.probe)
		}
		return b, nil
	}
	if len(hd.diag) > 0 && len(hd.diag) <= ftr.MaxDiagnostics && bytes.HasPrefix(bytes.TrimSpace(hd.diag), []byte("{")) {
		b.Diagnostics = append(json.RawMessage(nil), hd.diag...)
	} else if len(hd.diag) > ftr.MaxDiagnostics {
		b.Cut.Diagnostics = true
	}
	switch trigger {
	case "network_test":
		b.Probe = hd.probe
	case "person", "daily":
		if hd.probe != nil && now.Sub(hd.probeAt) < probeMaxAge {
			b.Probe = hd.probe
		}
	}
	return b, nil
}

// shortProbe is the v2 report without probes and without test.
func shortProbe(r *fieldreport.Report) *fieldreport.Report {
	c := copyReport(r)
	if c == nil {
		return nil
	}
	c.Probes = []fieldreport.Probe{}
	c.Test = nil
	return c
}

// seal runs the builder recovery and seals (§3.4, §3.5).
func (s *Session) seal(b *ftr.Bundle, deny []string, short bool) ([]byte, error) {
	if err := b.Sanitize(deny); err != nil {
		return nil, err
	}
	return ftr.SealFit(b, s.act.Member.ReportTo, short)
}

// refusedPath is the life entry's path for a refused bundle (never a
// value).
func refusedPath(err error) string {
	var ve *ftr.ValidateError
	if errors.As(err, &ve) {
		p := strings.ToLower(ve.Path)
		var b strings.Builder
		for _, r := range p {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '[' || r == ']' {
				b.WriteRune(r)
			}
		}
		if out := ftr.Cap(b.String(), 64); out != "" {
			return out
		}
	}
	if errors.Is(err, ftr.ErrTooLarge) {
		return "size"
	}
	return "build"
}

// makeReport builds, seals and queues one full bundle for trigger, when
// the caps allow (§4.1). probe is the network test's report (trigger
// network_test). Called on the recorder goroutine.
func (s *Session) makeReport(trigger string, probe *fieldreport.Report) (queued bool) {
	if s.dead.Load() {
		return false
	}
	now := s.now()
	s.mu.Lock()
	ok := s.capOKLocked(trigger, now)
	s.mu.Unlock()
	if !ok {
		return false
	}
	hd, err := s.hostData(trigger, false)
	if err != nil {
		s.denyUnreadable(trigger)
		return false
	}
	if trigger == "network_test" {
		hd.probe, hd.probeAt = probe, now
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.capOKLocked(trigger, now) {
		return false
	}
	b, err := s.bundleLocked(trigger, false, hd, now, false)
	if err != nil {
		return false
	}
	s.mu.Unlock()
	sealed, err := s.seal(b, hd.deny, false)
	s.mu.Lock()
	if err != nil {
		s.recordLifeLocked(ftr.Life{At: ftr.Time(now), Kind: ftr.LifeKindBundleRefused,
			BundleRefused: &ftr.LifeBundleRefused{Path: refusedPath(err)}})
		return false
	}
	if s.queueLocked(trigger, now, sealed) != nil {
		return false
	}
	s.noteMadeLocked(trigger, now)
	s.flushAllLocked(now)
	if s.up != nil {
		s.up.Kick(kickAfter)
	}
	return true
}

// denyUnreadable: a report was not built because the deny set could not
// be read (Repair 2, RS-1). A report a pass or an event fired waits, as
// while the engine is busy, and is tried again (at most every
// denyRetryEvery); `daily` is tried again by the next tick; `person`
// and `network_test` are refused (the person sees "error"; a network
// test's report is not kept for later).
func (s *Session) denyUnreadable(trigger string) {
	switch trigger {
	case "person", "network_test", "daily":
		return
	}
	s.mu.Lock()
	first := s.deferred == ""
	if first {
		s.deferredSince = s.now()
	}
	if s.deferred != "reconnected" {
		s.deferred = trigger
	}
	s.mu.Unlock()
	if !first {
		return
	}
	time.AfterFunc(denyRetryEvery, func() {
		s.post(func() {
			s.mu.Lock()
			trigger := s.deferred
			s.deferred = ""
			s.mu.Unlock()
			if trigger != "" {
				s.makeReport(trigger, nil)
			}
		})
	})
}

// denyRetryEvery: how soon a report the deny set stopped is tried again.
var denyRetryEvery = 2 * time.Minute

func (s *Session) noteMadeLocked(trigger string, now time.Time) {
	s.s.Seq++
	s.s.Last[trigger] = ftr.Time(now)
	s.s.LastReport = ftr.Time(now)
	if trigger == "person" {
		s.s.DayPerson++
	} else {
		s.s.DayN++
	}
}

// PersonReport is engine_fieldtest_report("person") (§4.1, §8, §11.1):
// a full bundle queued for the inbox and a short one as armored text.
// A second call within 2 minutes returns the same armor and queues
// nothing.
func (s *Session) PersonReport() (armor string, chunks int, queued bool, err error) {
	if s.dead.Load() {
		return "", 0, false, ErrOff
	}
	if !s.personMu.TryLock() {
		return "", 0, false, ErrBusy
	}
	defer s.personMu.Unlock()
	now := s.now()
	if s.personText != "" && now.Sub(s.personAt) < capPerson && !now.Before(s.personAt) {
		return s.personText, s.personN, s.personQ, nil
	}
	defer func() {
		if p := recover(); p != nil {
			s.panicked()
			armor, chunks, queued, err = "", 0, false, ErrInternal
		}
	}()
	// The full bundle, through the outbox (its caps apply).
	queued = s.makeReport("person", nil)
	// The short bundle, for the armor.
	hd, herr := s.hostData("person", true)
	if herr != nil {
		return "", 0, queued, ErrInternal
	}
	var text string
	n := 0
	for _, onlyLast := range []bool{false, true} {
		s.mu.Lock()
		b, berr := s.bundleLocked("person", true, hd, now, onlyLast)
		if berr == nil {
			b.Seq = s.s.Seq + 1
		}
		s.mu.Unlock()
		if berr != nil {
			return "", 0, queued, ErrInternal
		}
		sealed, serr := s.seal(b, hd.deny, true)
		if serr != nil {
			if errors.Is(serr, ftr.ErrTooLarge) {
				continue
			}
			s.mu.Lock()
			s.recordLifeLocked(ftr.Life{At: ftr.Time(now), Kind: ftr.LifeKindBundleRefused,
				BundleRefused: &ftr.LifeBundleRefused{Path: refusedPath(serr)}})
			s.mu.Unlock()
			return "", 0, queued, ErrInternal
		}
		t, k, aerr := ftr.Armor(sealed)
		if aerr != nil || k > ftr.MaxArmorChunks {
			continue
		}
		text, n = t, k
		break
	}
	if text == "" {
		return "", 0, queued, ErrTooLarge
	}
	s.personText, s.personN, s.personAt, s.personQ = text, n, now, queued
	return text, n, queued, nil
}

// ---- small helpers ----------------------------------------------------------

var (
	reWordCh   = regexp.MustCompile(`^[a-z0-9_:#.-]{0,32}$`)
	reVariant  = regexp.MustCompile(`^[a-z0-9:#-]{0,32}$`)
	reColo     = regexp.MustCompile(`^[A-Z]{3,4}$`)
	reLoc      = regexp.MustCompile(`^[A-Z]{2}$`)
	passOrigin = map[string]bool{"auto": true, "fall": true, "recheck": true, "person": true, "scope": true, "standby": true, "route": true}
)

// word keeps a closed word to the bundle's shape ("other" when not).
func word(s string) string {
	if reWordCh.MatchString(s) {
		return s
	}
	return "other"
}

func variantWord(s string) string {
	if reVariant.MatchString(s) {
		return s
	}
	return ""
}

func oneOf(s string, set map[string]bool) string {
	if set[s] {
		return s
	}
	return ""
}

func originWord(s string) string {
	if passOrigin[s] {
		return s
	}
	return "auto"
}

func netKindWord(s string) string {
	switch s {
	case "wifi", "cellular", "ethernet", "vpn", "none":
		return s
	case "mobile":
		return "cellular"
	}
	return "unknown"
}

func platformWord() string {
	switch runtime.GOOS {
	case "android", "linux", "windows", "ios":
		return runtime.GOOS
	case "darwin":
		return "macos"
	}
	return "linux"
}

func walkTrigger(kind string, recovery bool) string {
	switch kind {
	case "scheduled":
		return "scheduled"
	case "failure":
		if recovery {
			return "recovery"
		}
		return "failure"
	case "user", "on_demand", "drill":
		return "person"
	}
	return "scheduled"
}

func walkClasses(in map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range sortedKeys(in) {
		if len(out) >= 12 {
			break
		}
		key := k
		if !ftr.WalkClasses[key] {
			key = "other"
		}
		if _, dup := out[key]; dup {
			continue
		}
		out[key] = word(in[k])
	}
	return out
}

func ipOrEmpty(s string) string {
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return ""
	}
	return a.String()
}

func matchOr(re *regexp.Regexp, s string) string {
	if re.MatchString(s) {
		return s
	}
	return ""
}

func msOf(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int(d.Milliseconds())
}

func parseT(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(ftr.TimeFormat, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func tail[T any](xs []T, n int) []T {
	if len(xs) <= n {
		return xs
	}
	return append([]T(nil), xs[len(xs)-n:]...)
}

// copyReport deep-copies a v2 report (nil on failure).
func copyReport(r *fieldreport.Report) *fieldreport.Report {
	if r == nil {
		return nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil
	}
	var out fieldreport.Report
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return &out
}

// newRID is an outbox id: 16 base64url characters (12 random bytes),
// never the report_id.
func newRID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
