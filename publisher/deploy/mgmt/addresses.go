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
	"sync"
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
}

// ErrRelayUnreachable: no address of the relay answered on any port.
// Its text starts with the CLI's error code so the app can read it
// from stderr wherever the verb prints it.
var ErrRelayUnreachable = errors.New("E_RELAY_UNREACHABLE")

// ErrCallerNotAllowed: the relay answers on its data port but not on
// the management port. That fits a firewall rule opened for an address
// that is no longer the caller's (E_HELPER_IP_STALE).
var ErrCallerNotAllowed = errors.New("E_HELPER_IP_STALE")

// reachError carries one of the two codes, a plain detail and the
// transport error underneath.
type reachError struct {
	code   error
	detail string
	cause  error
}

func (e *reachError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.code.Error(), e.detail, e.cause)
	}
	return fmt.Sprintf("%s: %s", e.code.Error(), e.detail)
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

type probeResult struct {
	i   int
	err error
}

// probeAll runs the pinned handshake on cands[from:] at once, each
// until the deadline, and records the states. It returns the index of
// the best answering address (lowest index), or -1.
//
// Not waitAll: it stops at the first address that answers. That
// answer proves the firewall rule is in effect (one rule covers every
// address of the server), so each address ranked above it that has not
// answered gets one fresh attempt, and the best of those wins. A live
// in-use address is never passed over because the rule was slow.
func (c *Client) probeAll(ctx context.Context, port int, cands []candidate, states []AddressState, from int, waitAll bool, deadline time.Time) int {
	n := len(cands) - from
	if n <= 0 {
		return -1
	}
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan probeResult, n)
	for i := from; i < len(cands); i++ {
		go func(i int) {
			ch <- probeResult{i: i, err: c.handshakeUntil(pctx, cands[i].ip, port, deadline)}
		}(i)
	}
	best := -1
	for k := 0; k < n; k++ {
		r := <-ch
		setMgmtState(&states[r.i], r.err)
		if r.err == nil && (best == -1 || r.i < best) {
			best = r.i
		}
		if !waitAll && best != -1 {
			break
		}
	}
	cancel()
	if waitAll || best <= from {
		return best
	}
	// The rule is in effect: one fresh try for each address above.
	errs := make([]error, best-from)
	tried := make([]bool, best-from)
	var wg sync.WaitGroup
	for j := from; j < best; j++ {
		if states[j].Mgmt == AddrWrongServer {
			continue
		}
		tried[j-from] = true
		wg.Add(1)
		go func(j int) {
			defer wg.Done()
			errs[j-from] = c.pinnedHandshake(ctx, cands[j].ip, port)
		}(j)
	}
	wg.Wait()
	for j := best - 1; j >= from; j-- {
		if !tried[j-from] {
			continue
		}
		setMgmtState(&states[j], errs[j-from])
		if errs[j-from] == nil {
			best = j
		}
	}
	return best
}

func setMgmtState(s *AddressState, err error) {
	switch {
	case err == nil:
		s.Mgmt, s.Error = AddrAnswers, ""
	case errors.Is(err, ErrFingerprintMismatch):
		s.Mgmt, s.Error = AddrWrongServer, err.Error()
	default:
		s.Mgmt, s.Error = AddrNoAnswer, err.Error()
	}
}

// locate picks the address this run reaches the relay on. It sets
// c.route and c.states. A record with one known address (and no
// provider lookup to make) is left alone: c.route stays empty and the
// request dials rec.PublicIP as before.
//
// It returns an error only when it has proved that no address answers
// on the management port; the error is ErrCallerNotAllowed or
// ErrRelayUnreachable (see classifyUnreached).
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
	deadline := time.Now().Add(c.reachWindow(o))
	states := make([]AddressState, len(cands))
	for i, cand := range cands {
		states[i] = AddressState{IP: cand.ip.String(), Role: cand.role, Mgmt: AddrNotChecked}
	}
	looked := false
	lookup := func() int {
		looked = true
		from := len(cands)
		cands, states = c.addListed(ctx, prov, rec, o, cands, states)
		return from
	}
	best := -1
	if o.full {
		best = c.probeAll(ctx, rec.MgmtPort, cands, states, 0, true, deadline)
	} else {
		// The in-use address first and alone: when it answers, no
		// other address is contacted.
		err := c.pinnedHandshake(ctx, cands[0].ip, rec.MgmtPort)
		setMgmtState(&states[0], err)
		if err == nil {
			best = 0
		} else {
			if len(cands) == 1 && !o.only {
				// Nothing else on the record: ask the provider now
				// rather than after the window.
				lookup()
			}
			// Every address at once, the in-use one again when it only
			// timed out (the rule may have been late), each until the
			// deadline.
			from := 1
			if mayBeLateWindow(err) {
				from = 0
			}
			best = c.probeAll(ctx, rec.MgmtPort, cands, states, from, false, deadline)
		}
	}
	// Nothing on the record answered: ask the hosting company which
	// addresses it routes to the server, and try the new ones.
	if best == -1 && !looked && !o.only {
		if from := lookup(); from < len(cands) {
			best = c.probeAll(ctx, rec.MgmtPort, cands, states, from, o.full, deadline)
		}
	}
	c.states = states
	if o.full {
		probeDataAll(ctx, cands, states)
	}
	if best >= 0 {
		c.route = cands[best].ip
		return nil
	}
	// Something answered with another certificate and nothing proved
	// the pin: that is a refusal, as before, not "unreachable".
	for _, st := range states {
		if st.Mgmt == AddrWrongServer {
			return fmt.Errorf("%w (at %s)", ErrFingerprintMismatch, st.IP)
		}
	}
	return c.classifyUnreached(ctx, cands, states, nil)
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

// probeDataAll fills Data for every address at once.
func probeDataAll(ctx context.Context, cands []candidate, states []AddressState) {
	var wg sync.WaitGroup
	for i := range cands {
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
}

// classifyUnreached probes the data port of every address that did not
// answer on the management port and says which of the two it is:
// something answers on 443 (the relay lives; the firewall does not let
// this caller in) or nothing answers at all. cause is the transport
// error a call failed with, when there was one.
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
	for i := range cands {
		if states[i].Mgmt != AddrWrongServer && states[i].Data == AddrAnswers {
			alive = true
		}
	}
	if alive {
		return &reachError{code: ErrCallerNotAllowed,
			detail: "the relay answers people but not on its management port; this network's address may not be the one the firewall was opened for",
			cause:  cause}
	}
	return &reachError{code: ErrRelayUnreachable,
		detail: "no address of the relay answered", cause: cause}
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
		states[i] = AddressState{IP: cands[i].ip.String(), Role: cands[i].role, Mgmt: AddrNoAnswer}
	}
	if len(cands) == 0 {
		return err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dataProbeTimeout+time.Second)
	defer cancel()
	return c.classifyUnreached(cctx, cands, states, err)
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
