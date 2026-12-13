package mgmt

// F19: REACH THE RELAY ON ANY ADDRESS IT HAS.
//
// Every management call used to dial rec.PublicIP and nothing else.
// After the standby switch that address is the old standby; when it
// died (F18) nothing tried the server's own address, which still
// answered, and a timeout was read as "your network address changed".
//
// This file collects the addresses the record knows (in use, standby,
// the server's own IPv4), proves which one answers with a pinned TLS
// handshake inside the one firewall window (Hetzner's rule matches the
// source only, so one window covers every address of the server), and
// tells a dead relay apart from a firewall that does not know the
// caller's address.
//
// Rules that keep it safe:
//   - choosing happens only while connecting: the probe is a bare TLS
//     handshake, no request byte is written, so a signed call is never
//     sent twice;
//   - the handshake checks the pinned certificate, so an address that
//     answers with another certificate is marked wrong_server and never
//     receives a token;
//   - a record with one known address makes no extra handshake,
//     unless it names a reserved address but not the server's own one
//     (a relay switched before wave 7): then only the provider knows
//     the other address, and the handshake decides before any request;
//   - the standby is contacted only by the address flows and by
//     "Check now" (decisions.md, F19), never by people calls or an
//     automatic check, not even through the provider's address list;
//   - the firewall rule may take effect seconds after it was set (the
//     provider's apply is not waited on): a handshake that times out is
//     tried again, a fresh dial each time, until the caller's own
//     timeout, before an address is called dead.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"daal/publisher/deploy/provider"
)

// Address roles.
const (
	RoleInUse    = "in_use"
	RoleStandby  = "standby"
	RoleServer   = "server"
	RoleAttached = "attached"
	// RoleBound: named only by the relay's own bound_addresses.
	RoleBound = "bound"
)

// Per-address states for the management port and the data port.
const (
	AddrAnswers     = "answers"
	AddrNoAnswer    = "no_answer"
	AddrWrongServer = "wrong_server"
	AddrNotChecked  = "not_checked"
)

// AddressState is one address of the relay as this run saw it. It is
// the ONE per-address list (F18 and F19 share it): the management and
// data probes from outside, joined with what the relay says about the
// addresses it bound (/identity bound_addresses), when it says it.
type AddressState struct {
	IP   string `json:"ip"`
	Role string `json:"role"`
	// Mgmt is the pinned handshake on the management port.
	Mgmt string `json:"mgmt"`
	// Data is a TCP connect to the data port (443), when it was tried.
	Data  string `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
	// Relay's own statement (F18), present only when it named this
	// address in bound_addresses.
	Bound          bool  `json:"bound,omitempty"`
	OnInterface    *bool `json:"on_interface,omitempty"`
	AcceptsLocally *bool `json:"accepts_locally,omitempty"`
	LostCount      int   `json:"lost_count,omitempty"`
	RestoredCount  int   `json:"restored_count,omitempty"`
	// refused: the management port's last answer was a refusal (a TCP
	// reset), not a silence. Not serialized; classifyUnreached reads it
	// to tell a relay still starting from a firewall that drops the
	// caller.
	refused bool
}

// ErrRelayUnreachable: no address of the relay answered on any port.
// Its text starts with the CLI's error code so the app can read it
// from stderr wherever the verb prints it.
var ErrRelayUnreachable = errors.New("E_RELAY_UNREACHABLE")

// ErrCallerNotAllowed: the relay answers on its data port but not on
// the management port. That fits a firewall rule opened for an address
// that is no longer the caller's (E_HELPER_IP_STALE).
var ErrCallerNotAllowed = errors.New("E_HELPER_IP_STALE")

// ErrRelayStarting: the relay answers on its data port and its
// management port REFUSED the connect (a TCP reset), on every address
// that answers people. A refusal means the firewall let the call in and
// nothing listens yet: after a power-on the management service waits up
// to 90 s for the clock (cloud-init RELAY-TIME-SYNC) while sing-box
// already serves 443. A cloud firewall that does not know the caller
// drops instead (a timeout: ErrCallerNotAllowed). Nothing was sent.
var ErrRelayStarting = errors.New("E_RELAY_STARTING")

// reachError carries one of the codes, a plain detail and the transport
// error underneath.
type reachError struct {
	code   error
	detail string
	cause  error
	// starting: the addresses whose management port refused while their
	// data port answered (ErrRelayStarting only).
	starting []net.IP
	// unsent: no request of the client that classified this reached the
	// relay (Client.wrote == 0), so the relay cannot have acted on
	// anything this window asked. Per client, so per firewall window: a
	// verb that opens more than one window may have changed the relay in
	// an earlier one. Its text carries sentNone after the code.
	unsent bool
}

// sentNone follows the code in a reachError's text when nothing was
// sent ("E_HELPER_IP_STALE: sent=none: ..."). The wizard reads it
// (commands.rs SENT_NONE) and the app's disguise sheet says the
// disguise was not changed.
const sentNone = "sent=none"

// NothingSent: err is a reach error from a window whose client sent the
// relay no request. Only meaningful for a verb with one window.
func NothingSent(err error) bool {
	var re *reachError
	return errors.As(err, &re) && re.unsent
}

// startingAddrs is the addresses an ErrRelayStarting names, or nil for
// any other error.
func startingAddrs(err error) []net.IP {
	var re *reachError
	if errors.As(err, &re) && re.code == ErrRelayStarting {
		return re.starting
	}
	return nil
}

func (e *reachError) Error() string {
	code := e.code.Error()
	if e.unsent {
		code += ": " + sentNone
	}
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", code, e.detail, e.cause)
	}
	return fmt.Sprintf("%s: %s", code, e.detail)
}

func (e *reachError) Unwrap() []error {
	if e.cause != nil {
		return []error{e.code, e.cause}
	}
	return []error{e.code}
}

// Test seams.
var (
	// locateTimeout bounds each pinned handshake attempt while
	// locating. An attempt that times out is tried again until the
	// reach window (reachWindow) ends.
	locateTimeout = 5 * time.Second
	// retryPause keeps a fast-failing attempt from spinning.
	retryPause = 100 * time.Millisecond
	// dataProbeTimeout bounds the TCP connect to the data port.
	dataProbeTimeout = 3 * time.Second
	// dataPort is where the relay serves people (vless-reality).
	dataPort = 443
	// probeData is the data-port probe. Tests replace it: they cannot
	// listen on 443.
	probeData = func(ctx context.Context, ip net.IP) error {
		d := net.Dialer{Timeout: dataProbeTimeout}
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(dataPort)))
		if err != nil {
			return err
		}
		_ = c.Close()
		return nil
	}
	// startWait bounds how long a call waits for the management port of
	// a relay that answers people but refuses management (it has just
	// been powered on): the 90 s time-sync cap of the management unit,
	// its RestartSec 5, and a margin. Well inside EphemeralWindowSeconds.
	startWait = 100 * time.Second
	// startPause is the pause between two checks while waiting.
	startPause = 3 * time.Second
	// isRefused: the connect was refused (a TCP reset), as opposed to
	// dropped or timed out.
	isRefused = func(err error) bool {
		if err == nil {
			return false
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			return true
		}
		s := err.Error()
		return strings.Contains(s, "connection refused") || strings.Contains(s, "actively refused")
	}
)

// reachOpts tunes which addresses a call may use.
type reachOpts struct {
	// exclude is never used to reach the relay (the address being
	// bound or removed).
	exclude net.IP
	// only: reach the relay at rec.PublicIP and nowhere else (the
	// standby-add check exists to prove one address answers).
	only bool
	// full: probe every address (health on "Check now"), not just
	// until one answers.
	full bool
	// skipStandby: do not contact the standby, not even when the
	// provider lists it. The default for every call that is not an
	// address flow (decisions.md, F19: a sealed standby stays unlinked
	// for an operator inside Iran); health sets it unless "Check now".
	skipStandby bool
	// addressFlow: an address flow (assign-fip, bind, unbind, release,
	// the standby add), which exists for the case where the in-use
	// address is dead and may use every address of the box. The in-use
	// address gets a short head start and a short fresh attempt instead
	// of whole ones (headStart, freshAttempt; F19-SWAP-OVER-BUDGET).
	addressFlow bool
	// window is how long an address may take to answer before it is
	// called dead (the firewall rule may apply late). Zero: the HTTP
	// client's timeout.
	window time.Duration
	// onLocate sees the client after locate, whatever it found.
	onLocate func(c *Client, err error)
}

type candidate struct {
	ip   net.IP
	role string
}

// usableAddr drops what can never be a relay's address.
func usableAddr(ip net.IP) bool {
	return len(ip) > 0 && !ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast()
}

// candidates lists the record's addresses in order: in use, standby,
// server. Duplicates and the excluded address are dropped.
func candidates(rec *provider.OperatorRecord, o reachOpts) []candidate {
	var out []candidate
	add := func(ip net.IP, role string) {
		if !usableAddr(ip) {
			return
		}
		if len(o.exclude) > 0 && ip.Equal(o.exclude) {
			return
		}
		for _, c := range out {
			if c.ip.Equal(ip) {
				return
			}
		}
		out = append(out, candidate{ip: append(net.IP(nil), ip...), role: role})
	}
	add(rec.PublicIP, RoleInUse)
	if o.only {
		return out
	}
	if rec.Standby != nil && !o.skipStandby {
		add(rec.Standby.IP, RoleStandby)
	}
	add(rec.ServerIPv4, RoleServer)
	return out
}

// defaultReach is the reach for every call that is not an address flow:
// the standby stays quiet (decisions.md, F19).
var defaultReach = reachOpts{skipStandby: true}

// addressFlowReach is the reach of an address flow: every address of
// the box may carry the call, the standby included, and a dead in-use
// address costs a head start and a short fresh attempt.
var addressFlowReach = reachOpts{addressFlow: true}

// reachWindow: how long locate gives an address that times out. At
// least the caller's own timeout, so a firewall rule that applies a few
// seconds late is not read as a dead address or a stale caller.
func (c *Client) reachWindow(o reachOpts) time.Duration {
	w := o.window
	if w <= 0 && c.httpClient != nil {
		w = c.httpClient.Timeout
	}
	if w < locateTimeout {
		w = locateTimeout
	}
	return w
}

// mayBeLateWindow: the attempt got no answer in time, which is what a
// firewall rule that is not in effect yet looks like (Hetzner drops,
// it does not refuse). A refusal or a wrong certificate is final.
func mayBeLateWindow(err error) bool {
	if err == nil || errors.Is(err, ErrFingerprintMismatch) || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// pinnedHandshake does a TLS handshake with the client's pinned config
// and closes the connection. No request byte is written.
func (c *Client) pinnedHandshake(ctx context.Context, ip net.IP, port int) error {
	hctx, cancel := context.WithTimeout(ctx, locateTimeout)
	defer cancel()
	if c.handshake != nil {
		return c.handshake(hctx, ip, port)
	}
	if c.tlsConfig == nil {
		return errors.New("mgmt: no TLS config")
	}
	d := tls.Dialer{NetDialer: &net.Dialer{}, Config: c.tlsConfig.Clone()}
	conn, err := d.DialContext(hctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return conn.Close()
}

// handshakeUntil is the pinned handshake, tried again while it times
// out, a fresh dial each time, until the deadline. One attempt is
// always made.
func (c *Client) handshakeUntil(ctx context.Context, ip net.IP, port int, deadline time.Time) error {
	for {
		start := time.Now()
		actx, cancel := ctx, context.CancelFunc(func() {})
		if start.Before(deadline) {
			actx, cancel = context.WithDeadline(ctx, deadline)
		}
		err := c.pinnedHandshake(actx, ip, port)
		cancel()
		if !mayBeLateWindow(err) || ctx.Err() != nil || !time.Now().Before(deadline) {
			return err
		}
		if time.Since(start) < retryPause {
			select {
			case <-ctx.Done():
				return err
			case <-time.After(retryPause):
			}
		}
	}
}

// headStart is how long the in-use address is dialled alone before the
// others are (F19-SWAP-OVER-BUDGET). A live in-use address answers well
// inside it, so no other address is contacted. A people call keeps the
// whole attempt (the shape the F19 review pinned); an address flow gives
// it 0.3 of an attempt, because those flows exist for exactly the case
// where it is dead, and the L3 one has a 15 s budget.
func headStart(o reachOpts) time.Duration {
	if o.addressFlow {
		return locateTimeout * 3 / 10
	}
	return locateTimeout
}

// freshAttempt bounds the one fresh attempt an address still without an
// answer gets once another address answered. That answer proves the
// firewall rule is in effect (one rule covers every address of the
// server), so a fresh SYN reaches a live address at once; the attempt
// only has to outlast a round trip or two and a lost SYN. People calls
// and health keep a whole attempt; an address flow, which may carry its
// call over any address of the box (the pin is checked on each), 0.3 of
// one.
func freshAttempt(o reachOpts) time.Duration {
	if o.addressFlow && !o.full {
		return locateTimeout * 3 / 10
	}
	return locateTimeout
}

// race runs the pinned handshakes of one locate over l.cands[from:] and
// records the states. It returns the index of the best answering address
// (lowest index), or -1 when none answered before the deadline.
//
// Not waitAll (a call): the in-use address (from 0) is dialled alone
// for head; the others start when that runs out, or at once when it
// failed for good (refused, wrong certificate). It keeps being dialled
// meanwhile. From a later index (the provider's addresses, after
// nothing on the record answered) every address starts at once.
// beforeOthers runs just before the others start (the provider lookup
// of a one-address record) and may add candidates.
//
// waitAll (health): every address at once, each until it has an answer
// or a verdict. With a beforeOthers (a one-address record) the in-use
// address still gets its head start first: the provider is asked only
// when it has not answered by then, as before wave 8 (when it was asked
// only after nothing answered), so a check of a live relay does not
// call the provider or dial addresses the record does not name.
//
// In both, the first answer proves the firewall rule is in effect, so
// each address still without an answer (not waitAll: each ranked above
// the best) gets one fresh attempt, bounded by fresh, started at once
// next to the one still running; its verdict is final. Before that
// proof a timeout is tried again until the deadline (a rule that applies
// late). A live in-use address is therefore not passed over because the
// rule was slow, and a dead one costs head + an answer + fresh, not the
// whole window.
func (l *locator) race(ctx context.Context, from int, waitAll bool, head, fresh time.Duration, beforeOthers func()) int {
	if from >= len(l.cands) {
		return -1
	}
	rctx, cancel := context.WithCancel(ctx)
	// Every handshake started here has ended when race returns: the
	// cancel cuts the ones still running at once, and none is left
	// behind reading the client after locate returned.
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	type result struct {
		i     int
		fresh bool
		err   error
	}
	ch := make(chan result)
	send := func(r result) {
		select {
		case ch <- r:
		case <-rctx.Done():
		}
	}
	type slot struct {
		started, answered, origDone, freshOn, freshDone bool
	}
	slots := map[int]*slot{}
	get := func(i int) *slot {
		s := slots[i]
		if s == nil {
			s = &slot{}
			slots[i] = s
		}
		return s
	}
	final := func(i int) bool {
		s := get(i)
		if s.answered {
			return true
		}
		if s.freshOn {
			return s.freshDone
		}
		return s.origDone
	}
	running := 0
	launch := func(i int) {
		get(i).started = true
		running++
		ip := l.cands[i].ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			send(result{i: i, err: l.c.handshakeUntil(rctx, ip, l.port, l.deadline)})
		}()
	}
	launchFresh := func(i int) {
		get(i).freshOn = true
		running++
		ip := l.cands[i].ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			fctx, fcancel := context.WithTimeout(rctx, fresh)
			defer fcancel()
			send(result{i: i, fresh: true, err: l.c.pinnedHandshake(fctx, ip, l.port)})
		}()
	}
	othersStarted := false
	startOthers := func() {
		othersStarted = true
		if beforeOthers != nil {
			beforeOthers()
		}
		for i := from + 1; i < len(l.cands); i++ {
			launch(i)
		}
	}
	var headC <-chan time.Time
	if from > 0 || (waitAll && beforeOthers == nil) {
		launch(from)
		startOthers()
	} else {
		launch(from)
		t := time.NewTimer(head)
		defer t.Stop()
		headC = t.C
	}
	best := -1
	proof := false
	done := func() bool {
		if !waitAll && best == from {
			return true
		}
		if waitAll {
			for i := from; i < len(l.cands); i++ {
				if !final(i) {
					return running == 0
				}
			}
			return true
		}
		if best > from {
			for i := from; i < best; i++ {
				if !final(i) {
					return running == 0
				}
			}
			return true
		}
		return othersStarted && running == 0
	}
	for !done() {
		select {
		case <-ctx.Done():
			return best
		case <-headC:
			headC = nil
			if !othersStarted {
				startOthers()
			}
		case r := <-ch:
			running--
			// An address with a verdict keeps it, unless this is an
			// answer: the attempt still running beside its fresh one
			// can only add one.
			wasFinal := final(r.i)
			s := get(r.i)
			if r.fresh {
				s.freshDone = true
			} else {
				s.origDone = true
			}
			if s.answered || (wasFinal && r.err != nil) {
				continue
			}
			setMgmtState(&l.states[r.i], r.err)
			if r.err != nil {
				if r.i == from && !othersStarted && final(r.i) {
					// Failed for good before its head start ran out.
					startOthers()
				}
				continue
			}
			s.answered = true
			if best == -1 || r.i < best {
				best = r.i
			}
			if proof {
				continue
			}
			proof = true
			for j := from; j < len(l.cands); j++ {
				sj := get(j)
				if j == r.i || !sj.started || final(j) || (!waitAll && j > best) {
					continue
				}
				launchFresh(j)
			}
		}
	}
	return best
}

// locator is one locate's candidates, their states and its deadline.
type locator struct {
	c        *Client
	port     int
	cands    []candidate
	states   []AddressState
	deadline time.Time
}

func setMgmtState(s *AddressState, err error) {
	s.refused = false
	switch {
	case err == nil:
		s.Mgmt, s.Error = AddrAnswers, ""
	case errors.Is(err, ErrFingerprintMismatch):
		s.Mgmt, s.Error = AddrWrongServer, err.Error()
	default:
		s.Mgmt, s.Error = AddrNoAnswer, err.Error()
		s.refused = isRefused(err)
	}
}

// locate picks the address this run reaches the relay on. It sets
// c.route and c.states. A record with one known address (and no
// provider lookup to make) is left alone: c.route stays empty and the
// request dials rec.PublicIP as before.
//
// It returns an error only when it has proved that no address answers
// on the management port; the error is ErrCallerNotAllowed,
// ErrRelayStarting or ErrRelayUnreachable (see classifyUnreached).
func (c *Client) locate(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, o reachOpts) error {
	cands := candidates(rec, o)
	c.states = nil
	c.route = nil
	if len(cands) == 0 {
		if len(o.exclude) > 0 && len(rec.PublicIP) > 0 {
			return errors.New("mgmt: no address to reach the relay on other than the one being changed")
		}
		return nil
	}
	if len(cands) == 1 && !o.full && !needsLookup(prov, rec, o) {
		// One known address: no extra handshake. When it is not
		// rec.PublicIP (that one is excluded), the call goes there.
		if !cands[0].ip.Equal(rec.PublicIP) {
			c.route = cands[0].ip
		}
		return nil
	}
	l := &locator{c: c, port: rec.MgmtPort, cands: cands, deadline: time.Now().Add(c.reachWindow(o))}
	l.states = make([]AddressState, len(cands))
	for i, cand := range cands {
		l.states[i] = AddressState{IP: cand.ip.String(), Role: cand.role, Mgmt: AddrNotChecked}
	}
	// Health: the data port of every address is probed while the
	// management port is (HEALTH-SLOW-DEAD: one after the other, a dead
	// address cost both timeouts).
	var data dataProbes
	if o.full {
		data.start(ctx, l.cands, 0)
	}
	looked := false
	lookup := func() int {
		looked = true
		from := len(l.cands)
		l.cands, l.states = c.addListed(ctx, prov, rec, o, l.cands, l.states)
		return from
	}
	var beforeOthers func()
	if len(cands) == 1 && !o.only {
		// Nothing else on the record: ask the provider as soon as the
		// in-use address has had its head start without an answer
		// (health too), rather than after the window. When it answers
		// in time, the provider is not asked.
		beforeOthers = func() { lookup() }
	}
	fresh := freshAttempt(o)
	best := l.race(ctx, 0, o.full, headStart(o), fresh, beforeOthers)
	// Nothing on the record answered: ask the hosting company which
	// addresses it routes to the server, and try the new ones.
	if best == -1 && !looked && !o.only {
		if from := lookup(); from < len(l.cands) {
			best = l.race(ctx, from, o.full, 0, fresh, nil)
		}
	}
	if o.full {
		n := data.n
		data.start(ctx, l.cands, n)
		data.merge(l.states)
	}
	c.states = l.states
	if best >= 0 {
		c.route = l.cands[best].ip
		return nil
	}
	// Something answered with another certificate and nothing proved
	// the pin: that is a refusal, as before, not "unreachable".
	for _, st := range l.states {
		if st.Mgmt == AddrWrongServer {
			return fmt.Errorf("%w (at %s)", ErrFingerprintMismatch, st.IP)
		}
	}
	return c.classifyUnreached(ctx, l.cands, l.states, nil)
}

// dataProbes runs the data-port probes of a health check in the
// background; merge waits for them and writes Data.
type dataProbes struct {
	n   int
	wg  sync.WaitGroup
	mu  sync.Mutex
	got map[int]string
}

func (d *dataProbes) start(ctx context.Context, cands []candidate, from int) {
	if d.got == nil {
		d.got = map[int]string{}
	}
	for i := from; i < len(cands); i++ {
		d.wg.Add(1)
		go func(i int, ip net.IP) {
			defer d.wg.Done()
			st := AddrNoAnswer
			if probeData(ctx, ip) == nil {
				st = AddrAnswers
			}
			d.mu.Lock()
			d.got[i] = st
			d.mu.Unlock()
		}(i, cands[i].ip)
	}
	if len(cands) > d.n {
		d.n = len(cands)
	}
}

func (d *dataProbes) merge(states []AddressState) {
	d.wg.Wait()
	for i, st := range d.got {
		if i < len(states) {
			states[i].Data = st
		}
	}
}

// needsLookup: a one-address record that names a reserved address but
// not the server's own (a relay switched or moved before wave 7). Only
// the provider knows the other address, so locate runs (a handshake
// first, no request written) instead of dialling the one address
// blind.
func needsLookup(prov provider.Provider, rec *provider.OperatorRecord, o reachOpts) bool {
	// A record on the server's own address (no FloatingIPID) has
	// nothing the provider could add but the standby.
	if o.only || len(rec.ServerIPv4) > 0 || prov == nil || rec.FloatingIPID == "" {
		return false
	}
	_, ok := prov.(provider.AddressLister)
	return ok
}

// addListed appends the addresses the provider routes to the server
// that the record did not list, as RoleAttached. The excluded address
// and, under skipStandby, the standby are never added: the provider
// lists every reserved address attached to the server, the sealed
// standby included.
func (c *Client) addListed(ctx context.Context, prov provider.Provider, rec *provider.OperatorRecord, o reachOpts, cands []candidate, states []AddressState) ([]candidate, []AddressState) {
	if prov == nil {
		return cands, states
	}
	lister, ok := prov.(provider.AddressLister)
	if !ok {
		return cands, states
	}
	// A partial answer (the server read, the address list failed)
	// still carries the server's own address.
	ips, _ := lister.RelayAddresses(ctx, rec)
	for _, ip := range ips {
		if !usableAddr(ip) || (len(o.exclude) > 0 && ip.Equal(o.exclude)) {
			continue
		}
		if o.skipStandby && rec.Standby != nil && ip.Equal(rec.Standby.IP) {
			continue
		}
		dup := false
		for _, cand := range cands {
			if cand.ip.Equal(ip) {
				dup = true
				break
			}
		}
		if !dup {
			cands = append(cands, candidate{ip: append(net.IP(nil), ip...), role: RoleAttached})
			states = append(states, AddressState{IP: ip.String(), Role: RoleAttached, Mgmt: AddrNotChecked})
		}
	}
	return cands, states
}

// classifyUnreached probes the data port of every address that did not
// answer on the management port and says which it is: something
// answers on 443 and the management port refused (the relay lives and
// its management service is not up yet: ErrRelayStarting), something
// answers on 443 and the management port was silent (the firewall does
// not let this caller in: ErrCallerNotAllowed), or nothing answers at
// all (ErrRelayUnreachable). cause is the transport error a call failed
// with, when there was one.
func (c *Client) classifyUnreached(ctx context.Context, cands []candidate, states []AddressState, cause error) error {
	var wg sync.WaitGroup
	for i := range cands {
		if states[i].Mgmt == AddrWrongServer || states[i].Data != "" {
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if probeData(ctx, cands[i].ip) == nil {
				states[i].Data = AddrAnswers
			} else {
				states[i].Data = AddrNoAnswer
			}
		}(i)
	}
	wg.Wait()
	alive := false
	// dropped: an address answers people and its management port was
	// silent (a firewall that drops this caller). refusedIPs: it answers
	// people and its management port refused (nothing listens yet).
	dropped := false
	var refusedIPs []net.IP
	for i := range cands {
		if states[i].Mgmt != AddrWrongServer && states[i].Data == AddrAnswers {
			alive = true
			if states[i].refused {
				refusedIPs = append(refusedIPs, cands[i].ip)
			} else {
				dropped = true
			}
		}
	}
	// Nothing this client asked reached the relay: locate makes only
	// handshakes, and a call whose request was never written sent
	// nothing.
	unsent := c.wrote.Load() == 0 && c.answered.Load() == 0
	if len(refusedIPs) > 0 && !dropped {
		// The firewall let the call in (a refusal comes from the relay's
		// own kernel); the management service is not up yet. Not this
		// network's address.
		return &reachError{code: ErrRelayStarting,
			detail:   "the relay answers people but its management port refused the call; it may still be starting",
			cause:    cause,
			starting: refusedIPs,
			unsent:   unsent}
	}
	if alive {
		return &reachError{code: ErrCallerNotAllowed,
			detail: "the relay answers people but not on its management port; this network's address may not be the one the firewall was opened for",
			cause:  cause,
			unsent: unsent}
	}
	return &reachError{code: ErrRelayUnreachable,
		detail: "no address of the relay answered", cause: cause, unsent: unsent}
}

// reachFailure turns a call's transport error into a typed one. Other
// errors (an HTTP status, a refusal, a parse error) are returned as
// they are: the relay answered.
func (c *Client) reachFailure(ctx context.Context, rec *provider.OperatorRecord, o reachOpts, err error) error {
	if !isTransportFailure(err) {
		return err
	}
	var re *reachError
	if errors.As(err, &re) {
		return err
	}
	if len(c.states) > 0 && c.route == nil {
		// locate already classified; it would have returned.
		return err
	}
	var cands []candidate
	var states []AddressState
	if len(c.route) > 0 {
		cands = []candidate{{ip: c.route, role: RoleInUse}}
	} else {
		cands = candidates(rec, reachOpts{exclude: o.exclude, only: true})
	}
	states = make([]AddressState, len(cands))
	for i := range cands {
		states[i] = AddressState{IP: cands[i].ip.String(), Role: cands[i].role, Mgmt: AddrNoAnswer, refused: isRefused(err)}
	}
	if len(cands) == 0 {
		return err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dataProbeTimeout+time.Second)
	defer cancel()
	return c.classifyUnreached(cctx, cands, states, err)
}

// waitForMgmt waits for the management port of a relay that is still
// starting (ErrRelayStarting): every startPause it makes the pinned
// handshake to each address, until one answers (true) or until passes.
// No request byte is written and the provider is never called. A wrong
// certificate ends the wait at once (false): it is never a relay that
// is starting.
func (c *Client) waitForMgmt(ctx context.Context, port int, ips []net.IP, until time.Time) bool {
	for {
		if !time.Now().Before(until) {
			return false
		}
		t := time.NewTimer(startPause)
		select {
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C:
		}
		for _, ip := range ips {
			err := c.pinnedHandshake(ctx, ip, port)
			if err == nil {
				return true
			}
			if errors.Is(err, ErrFingerprintMismatch) {
				return false
			}
		}
	}
}

// isTransportFailure: the call got no answer at all (refused, reset,
// timed out). Not a refusal, a status, a wrong certificate or the
// caller giving up.
func isTransportFailure(err error) bool {
	if err == nil || errors.Is(err, ErrFingerprintMismatch) || errors.Is(err, context.Canceled) || HTTPStatus(err) != 0 {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var oe *net.OpError
	if errors.As(err, &oe) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// JoinBoundAddresses adds the relay's own statement about the addresses
// it bound (F18, /identity bound_addresses) to the outside picture, so
// there is ONE per-address list. An address the relay names that this
// run did not probe is added with the role "bound".
func JoinBoundAddresses(states []AddressState, id *RelayIdentity) []AddressState {
	if id == nil {
		return states
	}
	for _, b := range id.BoundAddresses {
		ip := net.ParseIP(b.IP)
		if ip == nil {
			continue
		}
		i := -1
		for k := range states {
			if net.ParseIP(states[k].IP).Equal(ip) {
				i = k
				break
			}
		}
		if i == -1 {
			states = append(states, AddressState{IP: ip.String(), Role: RoleBound, Mgmt: AddrNotChecked})
			i = len(states) - 1
		}
		on, acc := b.OnInterface, b.AcceptsLocally
		states[i].Bound = true
		states[i].OnInterface = &on
		states[i].AcceptsLocally = &acc
		states[i].LostCount = b.LostCount
		states[i].RestoredCount = b.RestoredCount
	}
	return states
}

// Route is the address this client reaches the relay on, when locate
// chose one; nil means rec.PublicIP.
func (c *Client) Route() net.IP { return c.route }

// AddressStates is the per-address picture locate left, or nil when it
// did not run (one known address).
func (c *Client) AddressStates() []AddressState { return c.states }
