package main

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The desktop (specs/desktop-proxy-mode-v1.md). The desktop engine is the
// phone's engine with one more inbound: no TUN, no routing, a loopback
// HTTP/SOCKS proxy (`mixed`, 127.0.0.1, a port the engine draws or the
// person picks) that the person's apps are pointed at. wb-client --proxy
// is that engine driven the way the desktop shell drives it: proxy mode
// on (engine_set_proxy_mode) before anything, no protect callback, no
// TUN; then the same connect calls a phone makes.
//
//	proxy       one desktop per family under test, connected by hand
//	            (engine_set_route) and asked, as an app:
//	              proxy_on          the engine said ok, enabled, a loopback
//	                                address in the drawn range
//	              closed_before     nothing listens before a route runs
//	              direct            the site is blocked without the proxy
//	              connect / socks5 / absolute
//	                                the full probe (nonce, payload both
//	                                ways, SHA-256) by NAME through each
//	                                kind of proxy request, plus a burst
//	                                over CONNECT; the target must see the
//	                                relay's address
//	              by_ip             the same by address over CONNECT
//	              name_at_relay     the name was resolved on the relay's
//	                                side (the lab internet's resolver saw
//	                                the relay ask), never here
//	              no_local_dns      the network's resolver, which this
//	                                machine's resolv.conf names, got no
//	                                question from it during the session
//	              origin_form       a non-proxy request is answered 400
//	              upgrade           ...and with Connection: Upgrade the
//	                                target's answer never comes back
//	              loopback          127.0.0.1 / localhost / *.localhost /
//	                                127/8, by CONNECT, SOCKS5 and absolute
//	                                form, and the proxy's own port: a
//	                                service on this machine saw nothing
//	              busy              proxy off while connected is refused
//	              closed_after      nothing listens after disconnect, and
//	                                the port is kept for the next connect
//	              off               proxy off with nothing running: ok
//	proxy (env) a second desktop per family whose own environment points
//	            every proxy variable at its own port (a desktop whose
//	            system proxy is the engine): it must connect and carry —
//	            an engine that honoured the variables would loop into
//	            itself.
//	proxy (so)  with WB_DESKTOP_SO set, a third desktop per family whose
//	            engine is the SHIPPED libdaalcore.so (and the libcronet.so
//	            beside it), driven through its C ABI by desktop-so.py:
//	            proxy on, connect, the three kinds by name, closed after.
//	            Unset: one skipped check that says so.
//	proxy-auto  the automatic connect's phones (ops_auto.go) as desktops:
//	            first, blocked first route, all blocked, fall-over (the
//	            proxy's address unchanged across the engine's own move);
//	            under a scenario that blocks something, one press judged
//	            against the scenario. Every carry is checked through the
//	            proxy and on the wire (the bytes went to that family's
//	            endpoint).
func init() {
	Ops["proxy"] = opProxy
	Ops["proxy-auto"] = func(rc *RunCtx) {
		a := &autoOp{rc: rc, phase: "op:proxy-auto", proxy: true}
		a.tap()
		if a.scenarioBlocks() {
			a.underScenario()
			return
		}
		first, partner, ok := a.first()
		if !ok {
			return
		}
		for _, ph := range []struct {
			name string
			run  func()
		}{
			{"blocked", func() { a.blockedFirst(first, partner) }},
			{"all-blocked", a.allBlocked},
			{"fall-over", a.fallOver},
		} {
			if autoPhoneWanted(ph.name) {
				ph.run()
			}
		}
	}
}

// ProxyPortMin / ProxyPortMax: the range the engine draws the port from
// (core/engine/proxymode.go). The rig repeats it, it does not import it.
const (
	ProxyPortMin = 20000
	ProxyPortMax = 32767
)

// proxyClosed: with no route running nothing listens on the proxy's port.
func (p *autoPhone) proxyClosed(step string, t0 time.Time) {
	if p.listen == "" {
		return
	}
	pr := ProbeVia(p.op.rc.Ctx, p.op.rc.P, p.listen, "connect", TargetIP, 0, true, 2*time.Second)
	closed := !pr.OK && strings.Contains(pr.Error, "connection refused")
	p.add(step, "", "proxy_closed", Pass, got(closed, Pass, Fail), got(closed, "", "with nothing running the proxy's port answered: "+pr.Error),
		map[string]any{"listen": p.listen, "probe_error": pr.Error}, t0)
}

type proxyDesk struct {
	rc     *RunCtx
	f      Family
	label  string
	c      *Client
	listen string
}

const proxyPhase = "op:proxy"

func (d *proxyDesk) add(id, expect, gotV, detail string, ev map[string]any, t0 time.Time) bool {
	r := d.rc.R
	saved := r.prefix
	r.prefix = saved + d.label + "."
	defer func() { r.prefix = saved }()
	return r.Add(d.f.Name, proxyPhase, id, expect, gotV, detail, ev, t0)
}

func opProxy(rc *RunCtx) {
	t0 := time.Now()
	// The network's own resolver, named in the desktop's resolv.conf: a
	// name this machine resolves for itself asks it, and it logs who.
	resolv := ""
	if err := rc.BringUpISPDNS(); err != nil {
		rc.R.Add("", proxyPhase, "world.isp_resolver", Pass, Fail, err.Error(), nil, t0)
	} else {
		resolv = filepath.Join(rc.P.Run, "proxy-resolv.conf")
		if err := os.WriteFile(resolv, []byte("nameserver "+ISPResolverIP+"\n"), 0o644); err != nil {
			rc.R.Add("", proxyPhase, "world.isp_resolver", Pass, Fail, err.Error(), nil, t0)
			resolv = ""
		}
	}
	for _, name := range rc.Want {
		f := rc.Fams[name]
		if f.Skip != "" {
			rc.R.Add(name, proxyPhase, "desktop", Skipped, Skipped, f.Skip, nil, time.Now())
			continue
		}
		if !contains(rc.Serve, name) {
			continue
		}
		proxyDesktop(rc, f, resolv)
		proxyEnvLoop(rc, f)
		proxyShipped(rc, f)
	}
}

// proxyShipped: the same desktop, but the engine is the SHIPPED library
// (WB_DESKTOP_SO: the directory tools/build-engine-desktop.sh wrote),
// dlopen()ed and called through its C ABI by desktop-so.py. What only the
// library can get wrong is here: its exports, and Cronet found beside
// the library rather than beside an executable.
func proxyShipped(rc *RunCtx, f Family) {
	dir := os.Getenv("WB_DESKTOP_SO")
	if dir == "" {
		rc.R.Add(f.Name, proxyPhase, "so", Skipped, Skipped, "WB_DESKTOP_SO is not set: the shipped libdaalcore.so was not driven in this world (tools/build-engine-desktop.sh <dir>, then WB_DESKTOP_SO=<dir>)", nil, time.Now())
		return
	}
	d := startDesk(rc, f, "so", ClientOpts{SO: dir})
	if d == nil {
		return
	}
	defer d.stop()
	t0 := time.Now()
	d.closed("closed_before_connect", t0)
	if !d.connect(time.Now()) {
		return
	}
	if f.Needs == "cronet" {
		t0 = time.Now()
		mapped := anyStrings(d.c.Event("set")["cronet_mapped"])
		want := filepath.Join(dir, "libcronet.so")
		if w, err := filepath.EvalSymlinks(want); err == nil {
			want = w
		}
		ok := len(mapped) == 1 && mapped[0] == want
		d.add("cronet_beside_the_library", Pass, got(ok, Pass, Fail), got(ok, "", fmt.Sprintf("mapped %v, want %s", mapped, want)),
			map[string]any{"mapped": mapped}, t0)
	}
	d.fetch("connect.by_name", "connect", BlockedName, SessionBurst, time.Now())
	d.fetch("socks5.by_name", "socks5", BlockedName, 0, time.Now())
	d.fetch("absolute.by_name", "absolute", BlockedName, 0, time.Now())
	t0 = time.Now()
	if ev := d.ask("disconnect", "down", 20*time.Second, t0); ev != nil {
		d.closed("closed_after_disconnect", t0)
	}
}

// startDesk brings up a desktop that holds the pack, proxy mode on.
func startDesk(rc *RunCtx, f Family, label string, o ClientOpts) *proxyDesk {
	d := &proxyDesk{rc: rc, f: f, label: label}
	t0 := time.Now()
	o.Pack, o.Auto, o.Proxy, o.Experimental = rc.Pack, true, true, f.Experimental
	c, err := StartClient(rc.P, "proxy-"+label+"-"+f.Name, o)
	if err != nil {
		d.add("ready", Pass, Fail, err.Error(), nil, t0)
		return nil
	}
	d.c = c
	if _, err := c.Wait(rc.Ctx, EngineConnectWait, "ready"); err != nil {
		detail := "the desktop did not come up: " + err.Error()
		if c.Died() {
			detail = "the engine process died: " + c.CrashSignature()
		}
		c.Stop()
		d.add("ready", Pass, Fail, detail, map[string]any{"client_dir": c.Dir, "stderr": c.StderrTail()}, t0)
		return nil
	}
	ev := c.Event("proxy")
	d.listen = str(ev, "listen")
	host, port := "", 0
	if h, ps, err := net.SplitHostPort(d.listen); err == nil {
		host = h
		port, _ = strconv.Atoi(ps)
	}
	var wrong []string
	if str(ev, "result") != "ok" || ev["enabled"] != true {
		wrong = append(wrong, fmt.Sprintf("result=%v enabled=%v", ev["result"], ev["enabled"]))
	}
	if host != "127.0.0.1" {
		wrong = append(wrong, "listen="+d.listen+": not the loopback address")
	}
	if o.ProxyPort > 0 && port != o.ProxyPort {
		wrong = append(wrong, fmt.Sprintf("the person chose %d and the engine listens on %d", o.ProxyPort, port))
	}
	if o.ProxyPort == 0 && (port < ProxyPortMin || port > ProxyPortMax) {
		wrong = append(wrong, fmt.Sprintf("drawn port %d is outside %d-%d", port, ProxyPortMin, ProxyPortMax))
	}
	pm, _ := ev["diag_proxy_mode"].(map[string]any)
	if pm["capable"] != true || pm["enabled"] != true || pm["listen"] != d.listen {
		wrong = append(wrong, fmt.Sprintf("diagnostics proxy_mode=%v", pm))
	}
	if init := c.Event("init"); init != nil {
		ev["data_plane"] = init["data_plane"]
	}
	if !d.add("proxy_on", Pass, got(len(wrong) == 0, Pass, Fail), strings.Join(wrong, "; "), ev, t0) {
		d.stop()
		return nil
	}
	return d
}

// ask sends one command and waits for its answer.
func (d *proxyDesk) ask(cmd, want string, wait time.Duration, t0 time.Time) map[string]any {
	if err := d.c.Send(cmd); err != nil {
		d.add("engine.survived", Pass, Fail, "could not send `"+cmd+"`: "+err.Error(), nil, t0)
		return nil
	}
	ev, err := d.c.Wait(d.rc.Ctx, wait, want)
	if err != nil {
		detail := "no answer to `" + cmd + "`: " + err.Error()
		if d.c.Died() {
			detail = "the engine process died during `" + cmd + "`: " + d.c.CrashSignature()
		}
		d.add("engine.survived", Pass, Fail, detail, map[string]any{"client_dir": d.c.Dir}, t0)
		return nil
	}
	return ev
}

// connect is the person choosing the family's route (engine_set_route).
func (d *proxyDesk) connect(t0 time.Time) bool {
	ev := d.ask("connect "+d.f.Name, "set", AutoPassWait, t0)
	if ev == nil {
		return false
	}
	e := str(ev, "error")
	return d.add("connected", Pass, got(e == "", Pass, Fail), got(e == "", "", str(ev, "stage")+": "+e),
		map[string]any{"route_id": ev["route_id"], "set_route_ms": ev["set_route_ms"]}, t0)
}

// fetch records one full probe through the proxy, judged on the
// relay's address at the target.
func (d *proxyDesk) fetch(id, kind, target string, burst int, t0 time.Time) ProbeResult {
	pr := ProbeVia(d.rc.Ctx, d.rc.P, d.listen, kind, target, burst, false, 15*time.Second)
	outcome, detail := got(pr.OK, Pass, Blocked), pr.Error
	if pr.OK && pr.Remote != Relay1EgressIP {
		outcome, detail = Fail, "the fetch succeeded but the target saw "+pr.Remote+", not the relay ("+Relay1EgressIP+")"
	}
	d.add(id, Pass, outcome, detail, map[string]any{"kind": kind, "target": target, "target_saw": pr.Remote, "nonce_ok": pr.NonceOK,
		"blob_bytes": pr.BlobBytes, "blob_sha256_ok": pr.BlobOK, "upload_bytes": pr.UploadBytes, "upload_sha256_ok": pr.UploadOK,
		"burst": pr.BurstN, "burst_ok": pr.BurstOK, "ms": pr.Ms}, t0)
	return pr
}

func (d *proxyDesk) closed(id string, t0 time.Time) {
	pr := ProbeVia(d.rc.Ctx, d.rc.P, d.listen, "connect", TargetIP, 0, true, 2*time.Second)
	closed := !pr.OK && strings.Contains(pr.Error, "connection refused")
	d.add(id, Pass, got(closed, Pass, Fail), got(closed, "", "the proxy's port answered: "+got(pr.OK, "a fetch went through", pr.Error)),
		map[string]any{"listen": d.listen, "probe_error": pr.Error}, t0)
}

func (d *proxyDesk) stop() {
	t0 := time.Now()
	if d.c.Died() {
		d.add("engine.survived", Pass, Fail, "the engine process died: "+d.c.CrashSignature(), map[string]any{"client_dir": d.c.Dir}, t0)
		return
	}
	bye := d.c.Stop()
	d.add("stopped", Pass, got(bye != nil, Pass, Fail), got(bye != nil, "", "no disconnect event: "+d.c.StderrTail()), map[string]any{"client_dir": d.c.Dir}, t0)
}

func proxyDesktop(rc *RunCtx, f Family, resolv string) {
	start := time.Now()
	d := startDesk(rc, f, "desk", ClientOpts{Resolv: resolv})
	if d == nil {
		return
	}
	defer d.stop()
	t0 := time.Now()
	d.closed("closed_before_connect", t0)
	pre := Probe(rc.Ctx, rc.P, false, 2*time.Second)
	d.add("direct.blocked", Blocked, got(pre.OK, Pass, Blocked), pre.Error, nil, t0)

	t0 = time.Now()
	if !d.connect(t0) {
		return
	}
	// The same name, three ways an app asks a proxy for it.
	d.fetch("connect.by_name", "connect", BlockedName, SessionBurst, time.Now())
	d.fetch("socks5.by_name", "socks5", BlockedName, 0, time.Now())
	d.fetch("absolute.by_name", "absolute", BlockedName, 0, time.Now())
	d.fetch("connect.by_ip", "connect", TargetIP, 0, time.Now())

	// Where the name was resolved: the lab internet's resolver is the
	// relay's; this machine never had it.
	t0 = time.Now()
	askers := inetAskers(rc.P, BlockedName+".")
	relaySide, local := 0, 0
	for _, a := range askers {
		switch {
		case a == ClientIP:
			local++
		default:
			relaySide++
		}
	}
	d.add("name_at_relay", Pass, got(relaySide > 0 && local == 0, Pass, Fail),
		got(relaySide > 0 && local == 0, "", fmt.Sprintf("the lab internet's resolver was asked for %s by %v", BlockedName, askers)),
		map[string]any{"askers": askers}, t0)

	// What a web page may make a browser send to the port, and every way
	// back into this machine.
	t0 = time.Now()
	pc := RunProxyCheck(rc.Ctx, rc.P, d.listen)
	d.add("origin_form", "400", strconv.Itoa(pc.OriginFormStatus), pc.OriginFormLine+" "+pc.OriginFormError,
		map[string]any{"line": pc.OriginFormLine}, t0)
	upOK := !pc.OriginUpgradeNonce && pc.OriginUpgradeError == ""
	d.add("origin_upgrade_reaches_nothing", Pass, got(upOK, Pass, Fail),
		got(upOK, "", got(pc.OriginUpgradeNonce, "the target's answer came back through an Upgrade request with no destination", "the proxy was not reachable to ask: "+pc.OriginUpgradeError)),
		map[string]any{"bytes_back": pc.OriginUpgradeBytes, "held_ms": pc.OriginUpgradeMs}, t0)
	var leaked []string
	results := map[string]int{}
	for _, t := range pc.Loopback {
		results[t.Result]++
		if t.Secret {
			leaked = append(leaked, t.Via+" "+t.Dest)
		}
	}
	lbOK := pc.Error == "" && len(pc.Loopback) > 0 && len(leaked) == 0 && pc.LoopbackAccepted == 0
	d.add("loopback_refused", Pass, got(lbOK, Pass, Fail),
		got(lbOK, "", fmt.Sprintf("%s accepted=%d leaked=%v", pc.Error, pc.LoopbackAccepted, leaked)),
		map[string]any{"tries": len(pc.Loopback), "accepted": pc.LoopbackAccepted, "results": results}, t0)

	// The switch is refused while a route runs.
	t0 = time.Now()
	if ev := d.ask("proxy off", "proxy", 20*time.Second, t0); ev != nil {
		ok := str(ev, "result") == "busy" && ev["enabled"] == true && str(ev, "listen") == d.listen
		d.add("off_while_connected_is_busy", Pass, got(ok, Pass, Fail), got(ok, "", fmt.Sprintf("%v", ev["answer"])), map[string]any{"answer": ev["answer"]}, t0)
	}

	// Disconnect: nothing listens; proxy mode and its port are kept.
	t0 = time.Now()
	if ev := d.ask("disconnect", "down", 20*time.Second, t0); ev == nil {
		return
	}
	d.closed("closed_after_disconnect", t0)
	if ev := d.ask("diag", "diag", 20*time.Second, t0); ev != nil {
		diag, _ := ev["diag"].(map[string]any)
		pm, _ := diag["proxy_mode"].(map[string]any)
		kept := pm["enabled"] == true && pm["listen"] == d.listen
		d.add("port_kept_for_next_connect", Pass, got(kept, Pass, Fail), got(kept, "", fmt.Sprintf("proxy_mode=%v", pm)), map[string]any{"proxy_mode": pm}, t0)
	}
	// The engine resolved nothing on this machine for the whole session.
	if resolv != "" {
		t0 = time.Now()
		n := 0
		for _, q := range ISPDNSRequests(rc.P.Run) {
			ts, err := time.Parse(time.RFC3339Nano, q.TS)
			if err == nil && !ts.Before(start) && strings.HasPrefix(q.From, ClientIP) {
				n++
			}
		}
		d.add("no_local_dns", "0", strconv.Itoa(n), got(n == 0, "", "this machine's resolver was asked during the session"),
			map[string]any{"resolver": ISPResolverIP}, t0)
		// The control: a lookup the engine's process does make on this
		// machine IS seen there. Without it, zero above could mean the
		// resolver was never reachable.
		t0 = time.Now()
		if ev := d.ask("lookup "+BlockedName, "lookup", 20*time.Second, t0); ev != nil {
			after := 0
			for _, q := range ISPDNSRequests(rc.P.Run) {
				ts, err := time.Parse(time.RFC3339Nano, q.TS)
				if err == nil && !ts.Before(start) && strings.HasPrefix(q.From, ClientIP) {
					after++
				}
			}
			d.add("no_local_dns.control", Pass, got(after > n, Pass, Fail),
				got(after > n, "", "a lookup made in the engine's process did not reach this machine's resolver: the zero above proves nothing"),
				map[string]any{"questions_after_lookup": after, "lookup": ev["addrs"], "lookup_error": ev["error"]}, t0)
		}
	}
	t0 = time.Now()
	if ev := d.ask("proxy off", "proxy", 20*time.Second, t0); ev != nil {
		ok := str(ev, "result") == "ok" && ev["enabled"] == false && str(ev, "listen") == ""
		d.add("off", Pass, got(ok, Pass, Fail), got(ok, "", fmt.Sprintf("%v", ev["answer"])), map[string]any{"answer": ev["answer"]}, t0)
	}
}

// proxyEnvLoop: the desktop's own environment names the engine's proxy
// (the person set the system proxy to it). The engine's own connections
// must not follow it.
func proxyEnvLoop(rc *RunCtx, f Family) {
	var b [2]byte
	_, _ = rand.Read(b[:])
	port := ProxyPortMin + int(binary.BigEndian.Uint16(b[:]))%(ProxyPortMax-ProxyPortMin+1)
	self := fmt.Sprintf("127.0.0.1:%d", port)
	var env []string
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		env = append(env, k+"=http://"+self)
	}
	env = append(env, "ALL_PROXY=socks5://"+self, "all_proxy=socks5://"+self, "NO_PROXY=", "no_proxy=")
	d := startDesk(rc, f, "env", ClientOpts{ProxyPort: port, Env: env})
	if d == nil {
		return
	}
	defer d.stop()
	t0 := time.Now()
	if !d.connect(t0) {
		return
	}
	d.fetch("connect.by_name", "connect", BlockedName, 0, time.Now())
}

// inetAskers: who asked the lab internet's resolver for name (the
// addresses, in order), from its log.
func inetAskers(p Paths, name string) []string {
	f, err := os.Open(filepath.Join(p.Logs(), "inet.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		i := strings.Index(l, "dns: A "+name+" ")
		if i < 0 {
			continue
		}
		j := strings.LastIndex(l, "(asked by ")
		if j < 0 {
			continue
		}
		a := strings.TrimSuffix(l[j+len("(asked by "):], ")")
		if h, _, err := net.SplitHostPort(a); err == nil {
			a = h
		}
		out = append(out, a)
	}
	return out
}
