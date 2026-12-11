package main

// address_keep.go: keeping a bound address on the interface (F18,
// relay-v1.7.1; specs/relay-v1.7.1.md).
//
// WHAT WENT WRONG. A standby address stopped answering on two relays
// while the provider still had it attached (2026-12-11). The address is
// added with `ip addr add` (defaultAddrAdd), so to systemd-networkd it is
// FOREIGN: netplan's generated unit for eth0 does not list it. Whenever
// networkd starts or reconfigures the link (its own restart after an
// Ubuntu update, `networkctl reload` of a changed unit, `netplan apply`),
// it drops every foreign address unless the .network says
// KeepConfiguration=. Nothing put the address back before the next
// reboot, and nothing reported it. After a standby promotion or an L3
// swap the address every phone dials is one of these, so the same event
// takes the whole relay off the air, not only the fallback.
//
// THREE LAYERS, all in this binary:
//
//  1. A networkd drop-in next to netplan's unit, with the constant body
//     networkdKeepBody: `[Network] KeepConfiguration=static`. It holds no
//     address, so no caller byte ever reaches /etc/systemd/network (T2),
//     and nothing has to be taken out of it at unbind (T5). Its folder is
//     named after the unit networkd itself says it uses for the link
//     (NETWORK_FILE= in /run/systemd/netif/links/<ifindex>), never a
//     hardcoded eth0. It is written at bind, by the keep loop and by the
//     boot unit; networkctl is NEVER called. networkd reads it at its
//     next start or reload, which is exactly the event that used to drop
//     the address, so the live interface is not touched in the middle of
//     a swap (reason 2 of "WHY A SYSTEMD ONESHOT AND NOT NETPLAN").
//     A failure to write it is a warning, not a refusal: layer 2 covers.
//
//  2. boundAddrKeepLoop: every 30 s, under addrMu, put back any recorded
//     address that is missing from the interface. It only ADDS records:
//     it never adopts, never removes and never writes a record, so the T4
//     and T5 rules of address.go hold. It lives in this process and not
//     in a systemd timer BECAUSE of addrMu: a separate process could add
//     an address back between unbind's live delete and its record
//     removal, leaving it configured with no record. Such an address can
//     never be removed through the API (T4) and would be held after the
//     provider took it back (T5).
//
//  3. /identity states the result (bound_addresses), never /health:
//     /health is the one route without a signature, and naming the bound
//     set there would hand a sealed standby to whoever reaches the port.
//
// The journal lines here name a count, never an address, to keep a sealed
// standby out of a log on a relay that can be seized.

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// networkdKeepDropInName is the drop-in's file name inside
// <unit>.network.d. Constant, and the only name unbind ever removes.
const networkdKeepDropInName = "60-daal-keep-bound.conf"

// networkdKeepBody is the drop-in, byte for byte, for every relay and
// every record set. KeepConfiguration=static: networkd keeps addresses
// and routes it did not configure and that never expire, when it starts
// or reconfigures the link. The DHCP primary is dynamic and is handled
// exactly as before.
const networkdKeepBody = "# Written by daal-relay-mgmt (F18). Do not edit.\n" +
	"# systemd-networkd keeps the addresses this relay added itself (its\n" +
	"# bound floating addresses) when it restarts or reloads, instead of\n" +
	"# dropping them as foreign. No address is named here.\n" +
	"[Network]\n" +
	"KeepConfiguration=static\n"

// defaultKeepEvery is how often the keep loop looks. A lost address is
// back within this long, whatever removed it.
const defaultKeepEvery = 30 * time.Second

// Where networkd keeps its state and its units on the box. Set on the
// server in run() and in the boot path, never in newServer, so a unit
// test cannot read or write the host's own networkd files.
const (
	defaultNetworkdLinkStateDir = "/run/systemd/netif/links"
	defaultNetworkdRunDir       = "/run/systemd/network"
	defaultNetworkdEtcDir       = "/etc/systemd/network"
)

// networkdUnitDirs are the folders a NETWORK_FILE= value may name. A
// value anywhere else is not trusted (the state file is written by
// networkd, but the path still becomes a folder name here).
var networkdUnitDirs = []string{
	"/run/systemd/network",
	"/etc/systemd/network",
	"/usr/lib/systemd/network",
	"/lib/systemd/network",
	"/usr/local/lib/systemd/network",
}

// networkUnitNameRe bounds the unit's base name before it becomes part of
// a path: no separator, no space, no newline, no leading dot.
var networkUnitNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._-]{0,199}\.network$`)

// keepStateLoaded and keepStateWritten are what /identity states as
// networkd_keep. Anything else starts with "absent: " and says why.
const (
	keepStateLoaded  = "loaded"  // networkd lists the drop-in for the link
	keepStateWritten = "written" // on disk; networkd reads it at its next start or reload
)

// boundAddrState is what the keep loop saw of one recorded address.
// Guarded by server.addrStateMu.
type boundAddrState struct {
	missing          bool // missing at the last look and not yet back
	LostCount        int
	RestoredCount    int
	LastLostUnix     int64
	LastRestoredUnix int64
	LastErr          string
}

// networkdUnitFor returns the base name of the .network unit networkd
// uses for iface, or "" and why not. hostile is true when the state file
// named something this code refuses to build a path from; that is worth
// a warning, while "networkd does not manage it" is just a fact.
func (s *server) networkdUnitFor(iface string) (unit, why string, hostile bool) {
	if !ifaceNameRe.MatchString(iface) {
		return "", "the interface name is not one this program uses", true
	}
	if s.networkdLinkStateDir != "" && s.ifaceIndex != nil {
		if idx, err := s.ifaceIndex(iface); err == nil && idx > 0 {
			vals, rerr := readNetworkdLinkState(filepath.Join(s.networkdLinkStateDir, strconv.Itoa(idx)))
			if rerr == nil {
				if v, ok := vals["NETWORK_FILE"]; ok {
					name, verr := checkNetworkFile(v)
					if verr != nil {
						return "", "networkd's link state names a unit this program does not trust (" + verr.Error() + ")", true
					}
					return name, "", false
				}
			}
		}
	}
	if s.networkdRunDir != "" {
		name := "10-netplan-" + iface + ".network"
		if st, err := os.Stat(filepath.Join(s.networkdRunDir, name)); err == nil && st.Mode().IsRegular() {
			return name, "", false
		}
	}
	return "", "networkd does not manage " + iface, false
}

// readNetworkdLinkState reads networkd's KEY=VALUE state file. Values
// keep their bytes except for one pair of surrounding double quotes.
func readNetworkdLinkState(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), 64*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out, sc.Err()
}

// checkNetworkFile accepts a NETWORK_FILE= value only when it is a clean
// absolute path in one of networkd's unit folders with a plain base name,
// and returns the base name.
func checkNetworkFile(v string) (string, error) {
	if v == "" {
		return "", errors.New("empty")
	}
	if !filepath.IsAbs(v) || filepath.Clean(v) != v {
		return "", errors.New("not a clean absolute path")
	}
	dir, base := filepath.Split(v)
	dir = strings.TrimSuffix(dir, "/")
	known := false
	for _, d := range networkdUnitDirs {
		if dir == d {
			known = true
			break
		}
	}
	if !known {
		return "", errors.New("not in a systemd network folder")
	}
	if !networkUnitNameRe.MatchString(base) {
		return "", errors.New("not a plain .network name")
	}
	return base, nil
}

// ensureNetworkdKeep makes sure the keep drop-in is on disk for iface's
// unit and returns what /identity states (loaded, written, or absent and
// why) plus a warning for the bind reply, "" when there is nothing to
// say. It never calls networkctl, and the same bytes are never written
// twice. Caller holds addrMu.
func (s *server) ensureNetworkdKeep(iface string) (state, warn string) {
	state, warn = s.ensureNetworkdKeepFile(iface)
	s.addrStateMu.Lock()
	s.keepState = state
	s.addrStateMu.Unlock()
	return state, warn
}

func (s *server) ensureNetworkdKeepFile(iface string) (state, warn string) {
	if s.networkdEtcDir == "" {
		return "absent: not configured in this process", ""
	}
	unit, why, hostile := s.networkdUnitFor(iface)
	if unit == "" {
		if hostile {
			return "absent: " + why, "the networkd keep rule was not written: " + why +
				"; the relay still puts a lost address back within " + s.keepInterval().String()
		}
		return "absent: " + why, ""
	}
	dir := filepath.Join(s.networkdEtcDir, unit+".d")
	path := filepath.Join(dir, networkdKeepDropInName)
	if cur, err := os.ReadFile(path); err != nil || string(cur) != networkdKeepBody {
		if werr := writeKeepDropIn(dir, path); werr != nil {
			return "absent: could not write " + path, "the networkd keep rule " + path + " could not be written (" +
				werr.Error() + "); the relay still puts a lost address back within " + s.keepInterval().String()
		}
	}
	if s.keepLoaded(iface, path) {
		return keepStateLoaded, ""
	}
	return keepStateWritten, ""
}

// writeKeepDropIn writes the constant body by a temporary file and a
// rename. 0755 and 0644: networkd reads it as systemd-network, not root.
func writeKeepDropIn(dir, path string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".keep-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(networkdKeepBody); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// keepLoaded reports whether networkd lists path among the link's
// drop-ins (NETWORK_FILE_DROPINS=), i.e. whether the rule is in force
// now and not only at networkd's next start.
func (s *server) keepLoaded(iface, path string) bool {
	if s.networkdLinkStateDir == "" || s.ifaceIndex == nil {
		return false
	}
	idx, err := s.ifaceIndex(iface)
	if err != nil || idx <= 0 {
		return false
	}
	vals, err := readNetworkdLinkState(filepath.Join(s.networkdLinkStateDir, strconv.Itoa(idx)))
	if err != nil {
		return false
	}
	want := filepath.Join(filepath.Base(filepath.Dir(path)), networkdKeepDropInName)
	for _, p := range strings.Fields(vals["NETWORK_FILE_DROPINS"]) {
		p = strings.Trim(p, `"`)
		if filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p)) == want {
			return true
		}
	}
	return false
}

// removeNetworkdKeep removes every keep drop-in this program wrote, and
// each folder it leaves empty. Called when the last record is gone.
// Best effort: a drop-in with no record left keeps nothing that is not
// already there.
func (s *server) removeNetworkdKeep() []string {
	if s.networkdEtcDir == "" {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(s.networkdEtcDir, "*.network.d", networkdKeepDropInName))
	var warns []string
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !errors.Is(err, os.ErrNotExist) {
			warns = append(warns, "the networkd keep rule "+m+" could not be removed: "+err.Error())
			continue
		}
		_ = os.Remove(filepath.Dir(m)) // only succeeds when empty
	}
	s.addrStateMu.Lock()
	s.keepState = ""
	s.addrStateMu.Unlock()
	return warns
}

func (s *server) keepInterval() time.Duration {
	if s.keepEvery > 0 {
		return s.keepEvery
	}
	return defaultKeepEvery
}

// keepBoundOnce is one look of the keep loop: every recorded address that
// is not on the interface is added again and checked by reading the
// interface back. It holds addrMu for the whole look, so it cannot
// interleave with a bind or an unbind. It only ADDS, and only records:
// it never adopts an address, never removes one and never writes a
// record. A box that cannot configure addresses is left alone.
func (s *server) keepBoundOnce() (restored, failed int) {
	s.addrMu.Lock()
	defer s.addrMu.Unlock()
	if s.addrCapability == nil {
		return 0, 0
	}
	if ok, _ := s.addrCapability(); !ok {
		return 0, 0
	}
	records, _, err := listBoundRecords(s.boundAddrDir)
	if err != nil || len(records) == 0 {
		s.pruneAddrState(nil)
		return 0, 0
	}
	s.pruneAddrState(records)
	iface, err := s.primaryIface()
	if err != nil {
		return 0, 0
	}
	// The keep rule too: written at bind, but a file that went missing
	// (or a relay bound before relay-v1.7.1 and rebooted into it) is
	// healed here. Same bytes, no write.
	s.ensureNetworkdKeep(iface)
	live, err := s.addrList(iface)
	if err != nil {
		return 0, 0
	}
	now := s.now().Unix()
	for _, want := range records {
		if containsIP(live, want) {
			s.withAddrState(want, func(st *boundAddrState) { st.missing = false })
			continue
		}
		s.withAddrState(want, func(st *boundAddrState) {
			if !st.missing {
				st.missing = true
				st.LostCount++
				st.LastLostUnix = now
			}
		})
		var ferr string
		if aerr := s.addrAdd(iface, want); aerr != nil {
			ferr = aerr.Error()
		} else if !s.addrPresent(iface, want) {
			ferr = "`ip addr add` reported success but the address is not on " + iface
		}
		if ferr != "" {
			failed++
			s.withAddrState(want, func(st *boundAddrState) { st.LastErr = ferr })
			continue
		}
		restored++
		s.withAddrState(want, func(st *boundAddrState) {
			st.missing = false
			st.RestoredCount++
			st.LastRestoredUnix = now
			st.LastErr = ""
		})
	}
	return restored, failed
}

func (s *server) withAddrState(ip net.IP, f func(*boundAddrState)) {
	s.addrStateMu.Lock()
	defer s.addrStateMu.Unlock()
	if s.addrState == nil {
		s.addrState = map[string]*boundAddrState{}
	}
	k := canonicalIP(ip)
	st := s.addrState[k]
	if st == nil {
		st = &boundAddrState{}
		s.addrState[k] = st
	}
	f(st)
}

// pruneAddrState forgets addresses that are no longer records.
func (s *server) pruneAddrState(records []net.IP) {
	s.addrStateMu.Lock()
	defer s.addrStateMu.Unlock()
	for k := range s.addrState {
		if !containsIP(records, net.ParseIP(k)) {
			delete(s.addrState, k)
		}
	}
}

// boundAddrKeepLoop runs keepBoundOnce at start and then every
// keepInterval until stop is closed. Serve mode only (run). The journal
// gets a count, never an address, and a failure is written once until it
// changes.
func (s *server) boundAddrKeepLoop(stop <-chan struct{}) {
	lastFailed := 0
	for {
		restored, failed := s.keepBoundOnce()
		if restored > 0 {
			s.logf("daal-relay-mgmt: put back %d bound address(es) that had gone from the interface", restored)
		}
		if failed > 0 && failed != lastFailed {
			s.logf("daal-relay-mgmt: %d bound address(es) are missing from the interface and could not be put back (/identity says more)", failed)
		}
		lastFailed = failed
		if !s.sleep(s.keepInterval(), stop) {
			return
		}
	}
}

// --- what /identity states ----------------------------------------------

// identityBoundAddress is one entry of /identity's bound_addresses. WIRE
// CONTRACT with publisher/deploy/mgmt.RelayIdentityBoundAddress.
type identityBoundAddress struct {
	IP string `json:"ip"`
	// OnInterface: the address is on the interface right now.
	OnInterface bool `json:"on_interface"`
	// AcceptsLocally: a TCP connection from the box to the address's
	// management port completes, so the kernel delivers to it. It says
	// nothing about whether the address is reachable from outside; that
	// is the publisher's own probe.
	AcceptsLocally bool `json:"accepts_locally"`
	// LostCount / RestoredCount: how often the keep loop found the
	// address gone, and put it back, since this program started.
	LostCount        int    `json:"lost_count"`
	RestoredCount    int    `json:"restored_count"`
	LastLostUnix     int64  `json:"last_lost_unix,omitempty"`
	LastRestoredUnix int64  `json:"last_restored_unix,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	// NetworkdKeep: "loaded", "written", or "absent: <why>".
	NetworkdKeep string `json:"networkd_keep"`
}

// boundAddressStatement builds bound_addresses. It takes no lock a
// mutating verb waits on (records are renamed into place, the interface
// is read from the kernel, the loop's counts have their own mutex), and
// the local connects happen with no lock held.
func (s *server) boundAddressStatement() []identityBoundAddress {
	records, _, err := listBoundRecords(s.boundAddrDir)
	if err != nil || len(records) == 0 {
		return nil
	}
	var live []net.IP
	if s.primaryIface != nil && s.addrList != nil {
		if iface, ierr := s.primaryIface(); ierr == nil {
			live, _ = s.addrList(iface)
		}
	}
	s.addrStateMu.Lock()
	keep := s.keepState
	out := make([]identityBoundAddress, 0, len(records))
	for _, ip := range records {
		e := identityBoundAddress{IP: canonicalIP(ip), OnInterface: containsIP(live, ip), NetworkdKeep: keep}
		if st := s.addrState[canonicalIP(ip)]; st != nil {
			e.LostCount, e.RestoredCount = st.LostCount, st.RestoredCount
			e.LastLostUnix, e.LastRestoredUnix, e.LastError = st.LastLostUnix, st.LastRestoredUnix, st.LastErr
		}
		out = append(out, e)
	}
	s.addrStateMu.Unlock()
	for i := range out {
		if out[i].NetworkdKeep == "" {
			out[i].NetworkdKeep = "absent: not looked at yet"
		}
		if out[i].OnInterface && s.dialLocal != nil && s.mgmtPort > 0 {
			out[i].AcceptsLocally = s.dialLocal(net.ParseIP(out[i].IP), s.mgmtPort) == nil
		}
	}
	return out
}

// defaultDialLocal opens and closes one TCP connection to ip:port.
func defaultDialLocal(ip net.IP, port int) error {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(canonicalIP(ip), strconv.Itoa(port)), time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

// defaultNetworkdStarted asks systemd when systemd-networkd last started,
// so a lost address can be matched to a networkd restart without SSH.
// The argv is constant. 0 when it cannot be told.
func defaultNetworkdStarted() int64 {
	out, err := exec.Command("systemctl", "show", "systemd-networkd.service",
		"-p", "ActiveEnterTimestamp", "--value", "--timestamp=unix").Output()
	if err != nil {
		return 0
	}
	return parseUnixTimestamp(string(out))
}

// parseUnixTimestamp reads systemctl's "--timestamp=unix" form, "@<seconds>".
func parseUnixTimestamp(v string) int64 {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "@") {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(v, "@"), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// defaultIfaceIndex is the kernel's index of a named interface.
func defaultIfaceIndex(name string) (int, error) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return 0, fmt.Errorf("interface %s: %w", name, err)
	}
	return ifc.Index, nil
}
