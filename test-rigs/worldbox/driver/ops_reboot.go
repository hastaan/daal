package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func init() {
	Ops["reboot"] = opReboot
	Ops["l3-fail"] = opL3Fail
}

// opReboot: the relay's management daemon restarts, and the provider
// reboots the box (RIG-REBOOT; wave 3 gate line "a rebooted box brings
// its standby address back"; design note 7.7, TW-12).
//
// Hosting companies reboot servers. A standby address is kernel state on
// the box: only the boot unit the management daemon wrote when it bound
// the address (daal-bound-addresses.service, `-reapply-addresses`) puts
// it back. If it does not, the publisher's paid fallback is silently
// gone.
//
//	standby rented and bound (standby add, sealed), then:
//	restart.*   systemctl restart daal-relay-mgmt inside the box
//	  replayed_address_token_refused  an address token the relay already
//	              honoured, presented again after the restart: refused
//	              (relay-v1.7.0 keeps used tokens on disk, TW-12; an older
//	              relay forgets them: recorded, not judged)
//	  fresh_token_honoured            control: a new token for the same
//	              request is authenticated (so the refusal is about the
//	              replay, not a dead daemon)
//	reboot.*    the provider's reboot action (fake cloud): every process
//	            and every address the box put on its NIC is gone; the box
//	            boots from its disk (box/init.py --reboot: bootcmd, then
//	            the enabled units)
//	  standby_address_back            the standby is on the NIC again and
//	              443 answers on it from the phone's side
//	  primary_serves                  r1's file still connects
//	  certificate_same                the data-plane certificate and its
//	              key pin are what they were (a reboot renews nothing it
//	              need not)
//	  replayed_address_token_refused  as above, across the reboot
//	  units_started                   what the boot started (recorded)
//	  firewall_from_ufw_files         the box firewall after the boot is
//	              what ufw saved on disk, rebuilt (a rule put into the
//	              kernel alone before the reboot is gone); so
//	              standby_address_back also proves the saved rules open
//	              443 (finding R11)
//
// How it fails: a daemon that writes no boot unit, or a boot unit that is
// not enabled, leaves standby_address_back red; the pinned relay-v1.6.0
// daemon keeps used tokens in memory only, so on it the replay after a
// restart is honoured (recorded on the pinned box).
func opReboot(rc *RunCtx) {
	const phase = "op:reboot"
	if !rc.standbyPrecheck(phase) {
		return
	}
	fams := rc.liveFamilies(phase)
	if len(fams) == 0 {
		return
	}
	addr, _, _, ok := rc.standbyAdd(phase, "sealed")
	if !ok {
		rc.standbyRemove(phase)
		return
	}
	defer rc.standbyRemove(phase)
	if pack, ok := rc.mintR1(phase, "reboot"); ok {
		rc.Pack = pack
	}
	certBefore, _ := rc.BoxFile("daal/tls-cert.pem")
	pinBefore, _ := rc.BoxFile("daal/tls-spki-sha256.b64")
	judged := rc.box.New() // what the rig built, not what the relay says (box_release.go)

	// Two used address tokens: authenticated, then refused by address
	// validation (an address the relay will never bind), so nothing on
	// the box changes. The nonce is spent either way.
	used := func(id string) (string, bool) {
		t0 := time.Now()
		ans, err := rc.MgmtProbe([]MgmtReq{{ID: id, Method: "POST", Path: "/bind-address", Body: `{"ip":"198.18.0.99"}`, Token: "sign", Op: "bind-address"}})
		a := ans[id]
		ok := err == nil && a.Status == 400 && a.Presented != ""
		rc.R.Add("", phase, id+".first_use_authenticated", Pass, got(ok, Pass, Fail),
			fmt.Sprintf("want 400 (authenticated, refused by address validation); got %d %s %v", a.Status, strings.TrimSpace(a.Body), err), nil, t0)
		return a.Presented, ok
	}
	replay := func(label, token string) {
		t0 := time.Now()
		ans, err := rc.MgmtProbe([]MgmtReq{
			{ID: "replay", Method: "POST", Path: "/bind-address", Body: `{"ip":"198.18.0.99"}`, Token: "raw:" + token},
			{ID: "fresh", Method: "POST", Path: "/bind-address", Body: `{"ip":"198.18.0.99"}`, Token: "sign", Op: "bind-address"},
		})
		if err != nil {
			rc.R.Add("", phase, label+".replayed_address_token_refused", Refused, Fail, err.Error(), nil, t0)
			return
		}
		r, f := ans["replay"], ans["fresh"]
		ev := map[string]any{"replay_status": r.Status, "replay_body": strings.TrimSpace(r.Body), "relay_release": rc.identity.RelayRelease}
		refused := r.Status == 401 || r.Status == 403
		if judged {
			rc.R.Add("", phase, label+".replayed_address_token_refused", Refused, got(refused, Refused, Fail),
				got(refused, "", fmt.Sprintf("the relay accepted a used token again (%d %s)", r.Status, strings.TrimSpace(r.Body))), ev, t0)
		} else {
			rc.R.Add("", phase, label+".replayed_address_token_refused", Skipped, Skipped,
				fmt.Sprintf("%s (it keeps used tokens in memory only); the replay got %d", rc.box.notJudged(), r.Status), ev, t0)
		}
		rc.R.Add("", phase, label+".fresh_token_honoured", Pass, got(f.Status == 400, Pass, Fail),
			fmt.Sprintf("a new token for the same request: want 400 (authenticated); got %d %s", f.Status, strings.TrimSpace(f.Body)), nil, t0)
	}

	// 1. The management daemon alone.
	tok1, ok1 := used("restart.token")
	t0 := time.Now()
	out, err := rc.BoxExec("systemctl", "restart", "daal-relay-mgmt")
	up := err == nil && rc.mgmtUp(20*time.Second)
	rc.R.Add("", phase, "restart.daemon_back", Pass, got(up, Pass, Fail), got(up, "", fmt.Sprintf("restart: %v %s; /health did not answer in 20 s", err, strings.TrimSpace(out))), nil, t0)
	if up && ok1 {
		replay("restart", tok1)
	}
	t0 = time.Now()
	still := contains(rc.relayAddrs(), addr)
	rc.R.Add("", phase, "restart.standby_still_bound", Pass, got(still, Pass, Fail), got(still, "", "a restart of the daemon dropped "+addr), nil, t0)

	// 2. The provider reboots the box.
	tok2, ok2 := used("reboot.token")
	// The box firewall as ufw left it, then a rule in the kernel only:
	// a real boot loads ufw's files, so the rule must not survive.
	t0 = time.Now()
	fwBefore, _ := sh(rc.Ctx, inNS(NSRelay1, "nft", "list", "table", "inet", "wb_ufw")...)
	_, canaryErr := sh(rc.Ctx, inNS(NSRelay1, "nft", "add", "rule", "inet", "wb_ufw", "input", "tcp", "dport", "1", "accept", "comment", `"wb-reboot-canary"`)...)
	if canaryErr != nil || strings.TrimSpace(fwBefore) == "" {
		rc.R.Add("", phase, "reboot.firewall_canary", Pass, Fail, fmt.Sprintf("could not read or mark the box firewall: %v", canaryErr), map[string]any{"before": fwBefore}, t0)
	}
	t0 = time.Now()
	code, body := rc.cloudAction("POST", "/v1/servers/"+rc.Rec.ServerID+"/actions/reboot")
	rebooted := code == 201
	rc.R.Add("", phase, "reboot.provider_action", Pass, got(rebooted, Pass, Fail), got(rebooted, "", fmt.Sprintf("HTTP %d %s", code, oneLine(body, 300))), nil, t0)
	if !rebooted {
		return
	}
	up = rc.mgmtUp(30 * time.Second)
	units, _ := os.ReadFile(filepath.Join(rc.P.Box(rc.Rec.ServerID), "state", "boot.rc"))
	rc.R.Add("", phase, "reboot.units_started", Skipped, Skipped, "recorded: "+strings.Join(strings.Fields(string(units)), " "), map[string]any{"boot_rc": string(units)}, t0)
	rc.R.Add("", phase, "reboot.daemon_back", Pass, got(up, Pass, Fail), got(up, "", "/health did not answer in 30 s after the reboot"), nil, t0)

	t0 = time.Now()
	fwAfter, _ := sh(rc.Ctx, inNS(NSRelay1, "nft", "list", "table", "inet", "wb_ufw")...)
	var fwWhy []string
	if strings.Contains(fwAfter, "wb-reboot-canary") {
		fwWhy = append(fwWhy, "a rule that lived only in the kernel survived the reboot: the firewall was not rebuilt from ufw's files")
	}
	if strings.TrimSpace(fwAfter) != strings.TrimSpace(fwBefore) && !strings.Contains(fwAfter, "wb-reboot-canary") {
		fwWhy = append(fwWhy, "the rebuilt firewall differs from the one ufw had before the reboot")
	}
	rc.R.Add("", phase, "reboot.firewall_from_ufw_files", Pass, got(len(fwWhy) == 0, Pass, Fail), strings.Join(fwWhy, "; "),
		map[string]any{"before": fwBefore, "after": fwAfter}, t0)

	t0 = time.Now()
	addrs := rc.relayAddrs()
	back := contains(addrs, addr) && rc.tcpFromClient(addr, 443)
	rc.R.Add("", phase, "reboot.standby_address_back", Pass, got(back, Pass, Fail),
		got(back, "", fmt.Sprintf("after the reboot the NIC holds %v and 443 on the standby %s answers: %v", addrs, addr, rc.tcpFromClient(addr, 443))),
		map[string]any{"standby": addr, "nic": addrs}, t0)
	for _, f := range fams[:1] {
		rc.sub(f, phase, "reboot.primary_serves", rc.Pack, Pass)
	}
	t0 = time.Now()
	certAfter, _ := rc.BoxFile("daal/tls-cert.pem")
	pinAfter, _ := rc.BoxFile("daal/tls-spki-sha256.b64")
	same := certAfter == certBefore && pinAfter == pinBefore && certBefore != ""
	rc.R.Add("", phase, "reboot.certificate_same", Pass, got(same, Pass, Fail),
		got(same, "", "the data-plane certificate or its pin changed across the reboot"),
		map[string]any{"cert_sha256_before": sha(certBefore), "cert_sha256_after": sha(certAfter)}, t0)
	if up && ok2 {
		replay("reboot", tok2)
	}
}

// opL3Fail: the failure path of an address move (RIG-REBOOT, third
// part). The relay binds the new address, but the helper's probe of it
// fails (here: the probe's packets to the new address are dropped on the
// relay's side, as a provider that routes the address to nobody would).
// assign-fip must then unbind the address from the box and give it back
// to the provider, and leave the record where it was.
//
//	verb.assign-fip.fails            the verb exits non-zero
//	record_unchanged                 public_ip still the old address
//	box_dropped_the_address          the NIC does not hold it, and the
//	                                 boot unit's list does not name it
//	address_given_back               the cloud deleted the reservation
//	old_file_still_connects          r1's file, which names the old
//	                                 address, still carries bytes
func opL3Fail(rc *RunCtx) {
	const phase = "op:l3-fail"
	if caps, _, _, _ := rc.Health(); !contains(caps, "bind-address") {
		rc.R.Add("", phase, "l3-fail", Skipped, Skipped, "this relay's daal-relay-mgmt does not advertise bind-address (run with --mgmt=tree)", nil, time.Now())
		return
	}
	fams := rc.liveFamilies(phase)
	oldIP := rc.Rec.PublicIP
	before := len(CloudRequests(rc.P))
	// Drop the helper's probe to every address the pool can issue: SYNs
	// from the publisher to 443 on those addresses, at the relay's NIC.
	rule := fmt.Sprintf("add table inet wb_l3fail; add chain inet wb_l3fail in { type filter hook input priority -10; }; "+
		"add rule inet wb_l3fail in ip saddr %s ip daddr { %s } tcp dport 443 drop", PublisherIP, strings.Join(FloatingIPPool, ", "))
	t0 := time.Now()
	if _, err := sh(rc.Ctx, inNS(NSRelay1, "nft", rule)...); err != nil {
		rc.R.Add("", phase, "probe_blocked", Pass, Fail, err.Error(), nil, t0)
		return
	}
	defer func() {
		_, _ = sh(context.Background(), inNS(NSRelay1, "nft", "delete", "table", "inet", "wb_l3fail")...)
	}()
	v := rc.Pub.AssignFIP(rc.Ctx)
	rc.MgmtWindowClosed(phase)
	rc.R.Add("", phase, "verb.assign-fip.fails", Fail, got(v.OK(), Pass, Fail), v.Tail(), map[string]any{"rc": v.RC}, t0)

	t0 = time.Now()
	rec, _ := rc.Pub.Record()
	rc.R.Add("", phase, "record_unchanged", Pass, got(rec.PublicIP == oldIP, Pass, Fail),
		got(rec.PublicIP == oldIP, "", "public_ip moved to "+rec.PublicIP+" although the probe failed"), nil, t0)

	t0 = time.Now()
	var held []string
	for _, a := range rc.relayAddrs() {
		if contains(FloatingIPPool, a) {
			held = append(held, a)
		}
	}
	listed := ""
	if entries, err := os.ReadDir(filepath.Join(rc.P.Box(rc.Rec.ServerID), "etc-upper", "daal", "bound-addresses")); err == nil {
		for _, e := range entries {
			listed += e.Name() + " "
		}
	}
	listedPool := false
	for _, a := range FloatingIPPool {
		listedPool = listedPool || strings.Contains(listed, a)
	}
	dropped := len(held) == 0 && !listedPool
	rc.R.Add("", phase, "box_dropped_the_address", Pass, got(dropped, Pass, Fail),
		got(dropped, "", fmt.Sprintf("the NIC still holds %v; the boot list names %q", held, strings.TrimSpace(listed))), nil, t0)

	t0 = time.Now()
	created, deleted := 0, 0
	for _, q := range CloudRequests(rc.P)[before:] {
		if q.Method == "POST" && q.Path == "/v1/floating_ips" && q.Status/100 == 2 {
			created++
		}
		if q.Method == "DELETE" && strings.HasPrefix(q.Path, "/v1/floating_ips/") && q.Status/100 == 2 {
			deleted++
		}
	}
	given := created > 0 && deleted == created
	rc.R.Add("", phase, "address_given_back", Pass, got(given, Pass, Fail),
		got(given, "", fmt.Sprintf("reserved %d, deleted %d", created, deleted)), nil, t0)
	if len(fams) > 0 {
		rc.sub(fams[0], phase, "old_file_still_connects", rc.Pack, Pass)
	}
}

// ---- the box from inside, and the provider's console ------------------

// boxInitPID is the pid (in the world's pid namespace) of the box's
// init.py: PID 1 of the box's own pid namespace.
func (rc *RunCtx) boxInitPID() (int, error) {
	dir := rc.P.Box(rc.Rec.ServerID)
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		cmd, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		args := strings.Split(string(bytes.TrimRight(cmd, "\x00")), "\x00")
		if len(args) > 2 && strings.HasPrefix(filepath.Base(args[0]), "python") && strings.HasSuffix(args[1], "init.py") &&
			strings.Contains(string(cmd), "\x00"+dir+"\x00") {
			return pid, nil
		}
	}
	return 0, fmt.Errorf("no init.py for %s", dir)
}

// BoxExec runs a command on the box: in its mount, pid and network
// namespaces and its root, with the environment the box's own scripts
// have (the shims first on PATH, the state directory the systemctl
// shim reads).
func (rc *RunCtx) BoxExec(args ...string) (string, error) {
	pid, err := rc.boxInitPID()
	if err != nil {
		return "", err
	}
	state := filepath.Join(rc.P.Box(rc.Rec.ServerID), "state")
	argv := []string{"nsenter", "-t", strconv.Itoa(pid), "-m", "-p", "-n", "-r", "-w", "--", "env",
		"PATH=" + rc.P.Shims() + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=/root", "WB_BOX_STATE=" + state, "WB_TIMESCALE=20"}
	return sh(rc.Ctx, append(argv, args...)...)
}

// mgmtUp waits until the relay's mgmt /health answers.
func (rc *RunCtx) mgmtUp(d time.Duration) bool {
	return waitFor(rc.Ctx, d, func() bool {
		ans, err := rc.MgmtProbe([]MgmtReq{{ID: "health", Method: "GET", Path: "/health"}})
		return err == nil && ans["health"].Status == 200
	})
}

// cloudAction calls the (fake) provider API the way its web console
// would, from the publisher's network, with the account's token.
func (rc *RunCtx) cloudAction(method, path string) (int, string) {
	tok, _ := os.ReadFile(rc.Pub.Path("cloud.token"))
	argv := inNS(NSPublisher, "curl", "-sS", "-o", "-", "-w", "\n%{http_code}", "--cacert", rc.P.CA(),
		"--resolve", "api.hetzner.cloud:443:"+CloudIP, "-X", method,
		"-H", "Authorization: Bearer "+strings.TrimSpace(string(tok)), "https://api.hetzner.cloud"+path)
	out, _ := sh(rc.Ctx, argv...)
	i := strings.LastIndex(out, "\n")
	if i < 0 {
		return 0, out
	}
	code, _ := strconv.Atoi(strings.TrimSpace(out[i+1:]))
	return code, out[:i]
}

func sha(s string) string {
	if s == "" {
		return ""
	}
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}
