// Publisher-alone wave (contract D2, D3): users-renew and relay-health.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"daal/publisher/deploy/cloudinit"
	"daal/publisher/deploy/health"
	"daal/publisher/deploy/mgmt"
	"daal/publisher/deploy/provider"
	"daal/publisher/deploy/relayports"
)

// renewList is a repeatable flag that appends to one shared, ordered
// list, so --ensure/--replace/--revoke are handled in argv order.
type renewList struct {
	action string
	into   *[]mgmt.RenewRequest
}

func (r renewList) String() string { return "" }
func (r renewList) Set(v string) error {
	*r.into = append(*r.into, mgmt.RenewRequest{Name: v, Action: r.action})
	return nil
}

// runUsersRenew: daal-deploy users-renew --record-file F --priv-key - \
//
//	--helper-ip IP --token-file T [--ensure rN]... [--replace rN]...
//	[--revoke rN]... [--progress-json]
//
// stdout: {"users_before":[...],"results":[{name,action,ok,error_code,
// error,creds}]}. Exit 0 whenever the roster was read (per-name failures
// are in the JSON), 1 when nothing could be done, 2 usage, 3 relay too
// old to list its people. Credentials appear on stdout only.
func runUsersRenew(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("users-renew", flag.ContinueOnError)
	fs.SetOutput(stderr)
	recordFile := fs.String("record-file", "", "OperatorRecord JSON path")
	privKeyFlag := fs.String("priv-key", "", "publisher Ed25519 private key (path | '-' for stdin)")
	helperIP := fs.String("helper-ip", "", "Helper's outbound public IP (firewall allowlist)")
	tokenFile := fs.String("token-file", "", "cloud-provider API token file")
	progressJSON := fs.Bool("progress-json", false, "one JSON line per person on stderr (never carries credentials)")
	var reqs []mgmt.RenewRequest
	fs.Var(renewList{mgmt.RenewEnsure, &reqs}, "ensure", "keep rN if the relay has them, add them if not (REPEATABLE)")
	fs.Var(renewList{mgmt.RenewReplace, &reqs}, "replace", "give rN fresh credentials whether or not the relay has them (REPEATABLE)")
	fs.Var(renewList{mgmt.RenewRevoke, &reqs}, "revoke", "make sure the relay does not have rN (REPEATABLE)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{
		"--record-file": *recordFile,
		"--priv-key":    *privKeyFlag,
		"--helper-ip":   *helperIP,
		"--token-file":  *tokenFile,
	}); err != nil {
		return 2
	}
	if err := mgmt.ValidateRenewRequests(reqs); err != nil {
		fmt.Fprintf(stderr, "users-renew: %v\n", err)
		return 2
	}
	rec, err := readRecord(*recordFile)
	if err != nil {
		fmt.Fprintf(stderr, "read record-file: %v\n", err)
		return 1
	}
	priv, err := readPrivKey(*privKeyFlag, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read priv-key: %v\n", err)
		return 1
	}
	defer zeroBytes(priv)
	prov, err := buildProviderFn(rec.Provider, *tokenFile, false)
	if err != nil {
		fmt.Fprintf(stderr, "build provider: %v\n", err)
		return 1
	}
	rep, err := mgmt.RenewUsersWithFW(ctx, prov, rec, priv, *helperIP, reqs, func(name, status string) {
		emitProgress(*progressJSON, stderr, "renew_user", "", map[string]any{"name": name, "status": status})
	})
	if err != nil {
		fmt.Fprintf(stderr, "users-renew: %v\n", err)
		if errors.Is(err, mgmt.ErrRelayRosterTooOld) {
			return 3
		}
		return 1
	}
	for _, r := range rep.Results {
		if r.Creds == nil {
			continue
		}
		for _, f := range mgmt.MissingFamilyCredentials(rec, r.Creds) {
			fmt.Fprintf(stderr, "warning: %s: this relay offers %q but reported no credential for it — %s\n",
				r.Name, f, mgmt.StaleArtifactHint)
		}
	}
	if err := json.NewEncoder(stdout).Encode(rep); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

// HealthServer is the server leg of a relay-health report.
type HealthServer struct {
	State string `json:"state"` // running|stopped|starting|missing|not_checked|error
	Error string `json:"error"`
}

// HealthReport is relay-health's stdout (contract D3). Wave 3 added
// the optional cert and relay members (specs/relay-v1.7.0.md §12):
//
//	"cert":  {"not_after_unix": N, "renews": bool, "source": "handshake"}
//	"relay": {"release": "...", "pinned": "relay-vX.Y.Z", "older": bool}
//
// and each way may carry cert_not_after_unix (health.WayResult).
type HealthReport struct {
	V          int                `json:"v"`
	CheckedAt  string             `json:"checked_at"`
	Server     HealthServer       `json:"server"`
	Management *mgmt.MgmtHealth   `json:"management"`
	Ways       []health.WayResult `json:"ways"`
	Limits     []string           `json:"limits"`
	// Wave 3 (specs/relay-v1.7.0.md §12). Both optional: an older
	// caller ignores them, and each is absent when there is nothing true
	// to say.
	Cert  *HealthCert  `json:"cert,omitempty"`
	Relay *HealthRelay `json:"relay,omitempty"`
}

// HealthCert is when the relay's data-plane certificate ends. The date
// comes from the handshakes of the ways, only from a leaf whose key is
// the pinned key, so it works for old relays too.
type HealthCert struct {
	NotAfterUnix int64 `json:"not_after_unix"`
	// Renews is /identity's renews_cert; false when not stated.
	Renews bool `json:"renews"`
	// Source is always "handshake" today.
	Source string `json:"source"`
}

// HealthRelay is the relay's stated release next to the one this helper
// builds relays from.
type HealthRelay struct {
	// Release is /identity's relay_release; empty when not stated.
	Release string `json:"release"`
	Pinned  string `json:"pinned"`
	// Older is true when Release (empty counts as relay-v1.6.0) is
	// earlier than Pinned. "tree" and anything that is not
	// relay-vX.Y.Z give false.
	Older bool `json:"older"`
}

// healthCert is the earliest pinned NotAfter over the ways that
// answered, or nil when no way answered with the pin.
func healthCert(ways []health.WayResult, id *mgmt.RelayIdentity) *HealthCert {
	var earliest int64
	for _, w := range ways {
		if w.State != health.WayAnswers || w.CertNotAfterUnix <= 0 {
			continue
		}
		if earliest == 0 || w.CertNotAfterUnix < earliest {
			earliest = w.CertNotAfterUnix
		}
	}
	if earliest == 0 {
		return nil
	}
	return &HealthCert{NotAfterUnix: earliest, Renews: id != nil && id.RenewsCert, Source: "handshake"}
}

// healthRelay is nil when /identity could not be read: then nothing is
// known about the release, and a guess is not made.
func healthRelay(id *mgmt.RelayIdentity, pinned string) *HealthRelay {
	if id == nil {
		return nil
	}
	return &HealthRelay{Release: id.RelayRelease, Pinned: pinned, Older: relayReleaseOlder(id.RelayRelease, pinned)}
}

// relayReleaseOlder compares relay-vX.Y.Z tags. An empty stated release
// is relay-v1.6.0, the last release that did not state one.
func relayReleaseOlder(stated, pinned string) bool {
	if stated == "" {
		stated = "relay-v1.6.0"
	}
	a, ok := parseRelayRelease(stated)
	if !ok {
		return false
	}
	b, ok := parseRelayRelease(pinned)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func parseRelayRelease(tag string) ([3]int, bool) {
	var v [3]int
	rest, ok := strings.CutPrefix(tag, "relay-v")
	if !ok {
		return v, false
	}
	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" || len(p) > 6 || (len(p) > 1 && p[0] == '0') {
			return v, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Honest limits, always stated.
const (
	LimitInsideCountryUnknown = "inside_country_unknown"
	LimitUDPNotTested         = "udp_not_tested"
)

// healthProbeWays is a test seam.
var healthProbeWays = health.ProbeWays

// relayHealthMgmt is the management leg; a test seam.
var relayHealthMgmt = mgmt.HealthWithFWOpts

// runRelayHealth: daal-deploy relay-health --record-file F --priv-key - \
//
//	--helper-ip IP [--token-file T] [--timeout 8s]
//
// Read-only apart from the usual temporary firewall rule. Exit 0 whenever
// a report was produced, 1 for a bad record or key, 2 usage.
func runRelayHealth(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("relay-health", flag.ContinueOnError)
	fs.SetOutput(stderr)
	recordFile := fs.String("record-file", "", "OperatorRecord JSON path")
	privKeyFlag := fs.String("priv-key", "", "publisher Ed25519 private key (path | '-' for stdin)")
	helperIP := fs.String("helper-ip", "", "Helper's outbound public IP (firewall allowlist)")
	tokenFile := fs.String("token-file", "", "cloud-provider API token file (without it the server and management legs are not checked)")
	timeout := fs.Duration("timeout", 8*time.Second, "per-probe timeout")
	// F19: the standby is probed only when asked ("Check now"): an
	// automatic check leaves a sealed standby alone.
	probeStandby := fs.Bool("probe-standby", false, "also check the standby address (management and data port)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	req := map[string]string{"--record-file": *recordFile, "--priv-key": *privKeyFlag}
	if *tokenFile != "" {
		req["--helper-ip"] = *helperIP
	}
	if err := requireAll(stderr, req); err != nil {
		return 2
	}
	rec, err := readRecord(*recordFile)
	if err != nil {
		fmt.Fprintf(stderr, "read record-file: %v\n", err)
		return 1
	}
	priv, err := readPrivKey(*privKeyFlag, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read priv-key: %v\n", err)
		return 1
	}
	defer zeroBytes(priv)

	rep := HealthReport{
		V:          1,
		CheckedAt:  time.Now().UTC().Format(time.RFC3339),
		Server:     HealthServer{State: "not_checked"},
		Management: &mgmt.MgmtHealth{State: mgmt.MgmtNotChecked},
		Ways:       []health.WayResult{},
		Limits:     []string{LimitInsideCountryUnknown},
	}

	// HEALTH-SLOW-DEAD: the ways the record names are probed while the
	// server and management legs run, not after them. With the in-use
	// address dead the management leg takes seconds (a firewall window
	// opened and closed at the provider, a fresh attempt on the dead
	// address) and the ways a whole timeout; one after the other kept
	// "Checking…" up far longer than either. The relay's own statement
	// (/identity) still decides which ways are reported: what it adds,
	// or a cover host or pin it states differently, is probed after.
	earlyWays, _ := healthWays(rec, nil)
	earlyOpts := health.WayProbeOpts{CoverSNI: rec.CoverSNI, CertPin: rec.TLSCertSHA256, Timeout: *timeout}
	earlyCh := make(chan []health.WayResult, 1)
	earlyIP := append(net.IP(nil), rec.PublicIP...)
	go func() { earlyCh <- healthProbeWays(ctx, earlyIP, earlyWays, earlyOpts) }()

	if *tokenFile != "" {
		prov, perr := buildProviderFn(rec.Provider, *tokenFile, false)
		if perr != nil {
			rep.Server = HealthServer{State: "error", Error: perr.Error()}
			rep.Management = &mgmt.MgmtHealth{State: mgmt.MgmtError, Error: perr.Error()}
		} else {
			if st, ok := prov.(provider.ServerStater); ok {
				sctx, cancel := context.WithTimeout(ctx, 2**timeout)
				state, serr := st.ServerState(sctx, rec)
				cancel()
				if serr != nil {
					rep.Server = HealthServer{State: "error", Error: serr.Error()}
				} else {
					rep.Server = HealthServer{State: state}
				}
			}
			switch rep.Server.State {
			case provider.ServerMissing, provider.ServerStopped:
				// Nothing can answer; opening a firewall rule for a
				// server that is gone or off would only fail.
				rep.Management = &mgmt.MgmtHealth{State: mgmt.MgmtNotChecked, Error: "the server is " + rep.Server.State}
			default:
				mctx, cancel := context.WithTimeout(ctx, 6**timeout)
				rep.Management = relayHealthMgmt(mctx, prov, rec, priv, *helperIP, *timeout, *probeStandby)
				cancel()
			}
		}
	}

	ways, anyUDP := healthWays(rec, rep.Management.Identity)
	coverSNI, pin := rec.CoverSNI, rec.TLSCertSHA256
	if id := rep.Management.Identity; id != nil {
		if id.CoverSNI != "" {
			coverSNI = id.CoverSNI
		}
		if id.TLSCertSHA256 != "" {
			pin = id.TLSCertSHA256
		}
	}
	opts := health.WayProbeOpts{CoverSNI: coverSNI, CertPin: pin, Timeout: *timeout}
	rep.Ways = joinWayResults(ctx, rec.PublicIP, ways, opts, earlyOpts, <-earlyCh)
	rep.Cert = healthCert(rep.Ways, rep.Management.Identity)
	rep.Relay = healthRelay(rep.Management.Identity, cloudinit.PinnedRelayRelease)
	if anyUDP {
		rep.Limits = append(rep.Limits, LimitUDPNotTested)
	}
	if err := json.NewEncoder(stdout).Encode(rep); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

// joinWayResults reports ways, in their order: a way the early probe
// already answered for, with the same cover host and pin, keeps that
// result; the rest are probed now, together.
func joinWayResults(ctx context.Context, ip net.IP, ways []health.Way, opts, earlyOpts health.WayProbeOpts, early []health.WayResult) []health.WayResult {
	type key struct {
		family string
		port   int
		udp    bool
	}
	have := map[key]health.WayResult{}
	if opts.CoverSNI == earlyOpts.CoverSNI && opts.CertPin == earlyOpts.CertPin {
		for _, r := range early {
			have[key{r.Family, r.Port, r.UDP}] = r
		}
	}
	var missing []health.Way
	for _, w := range ways {
		if _, ok := have[key{w.Family, w.Port, w.UDP}]; !ok {
			missing = append(missing, w)
		}
	}
	if len(missing) > 0 {
		for _, r := range healthProbeWays(ctx, ip, missing, opts) {
			have[key{r.Family, r.Port, r.UDP}] = r
		}
	}
	out := make([]health.WayResult, 0, len(ways))
	for _, w := range ways {
		if r, ok := have[key{w.Family, w.Port, w.UDP}]; ok {
			out = append(out, r)
		}
	}
	return out
}

// healthWays lists the ways in to probe: the relay's own statement when
// it gave one, otherwise the record's direct candidates on their
// canonical ports.
func healthWays(rec *provider.OperatorRecord, id *mgmt.RelayIdentity) ([]health.Way, bool) {
	var out []health.Way
	seen := map[string]bool{}
	anyUDP := false
	add := func(family string, port int) {
		if family == "" || seen[family] {
			return
		}
		seen[family] = true
		ep := relayports.For(family)
		if port <= 0 {
			port = ep.Port
		}
		if ep.UDP {
			anyUDP = true
		}
		out = append(out, health.Way{Family: family, Port: port, UDP: ep.UDP})
	}
	if id != nil && len(id.Families) > 0 {
		for _, f := range id.Families {
			add(f.Family, f.Port)
		}
		return out, anyUDP
	}
	for _, c := range rec.Candidates {
		if c.ExposureMode != "" && c.ExposureMode != "direct_vps" {
			continue // reached through a CDN, not at the relay's address
		}
		add(c.Family, 0)
	}
	return out, anyUDP
}
